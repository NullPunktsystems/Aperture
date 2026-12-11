package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/aperture/pkg/livery"
	"github.com/Ingeniumware/aperture/pkg/model"
)

const (
	// VaultMagic identifies an Aperture v1 zero-knowledge encrypted vault file.
	VaultMagic = "APTVLT01"

	// VaultVersion is the binary header format version.
	VaultVersion uint16 = 1

	// VaultKDFPBKDF2SHA512HKDF identifies PBKDF2-HMAC-SHA512 -> HKDF-SHA512.
	VaultKDFPBKDF2SHA512HKDF uint16 = 1

	// VaultDefaultIterations is the production PBKDF2-HMAC-SHA512 iteration count (OWASP 2024+).
	VaultDefaultIterations uint32 = 600_000

	// VaultMinIterations is the minimum PBKDF2 iteration count enforced by the public API.
	VaultMinIterations uint32 = 600_000

	// VaultMaxIterations caps KDF work on untrusted files to prevent CPU DoS.
	VaultMaxIterations uint32 = 10_000_000

	// VaultHeaderSize is the fixed authenticated binary header length in bytes:
	// magic(8) + version(2) + kdfID(2) + iterations(4) + bucketSize(4) + salt(32) + nonce(12).
	VaultHeaderSize = 64

	// VaultSaltSize is the per-save CSPRNG salt length in bytes.
	VaultSaltSize = 32

	// VaultNonceSize is the standard AES-256-GCM nonce length in bytes.
	VaultNonceSize = 12

	// VaultGCMTagSize is the AES-256-GCM authentication tag length in bytes.
	VaultGCMTagSize = 16

	// VaultMinBucketSize is the smallest power-of-two padded payload bucket (64 KiB).
	VaultMinBucketSize uint32 = 64 * 1024

	// VaultMaxBucketSize is the maximum power-of-two padded payload bucket (64 MiB).
	VaultMaxBucketSize uint32 = 64 * 1024 * 1024

	// VaultMaxFileSize is the maximum accepted encrypted vault blob size on disk or over the wire.
	VaultMaxFileSize = VaultHeaderSize + int(VaultMaxBucketSize) + VaultGCMTagSize

	// SchemaProjectBundle identifies a full serialized Aperture project bundle.
	SchemaProjectBundle = "aperture.bundle.v1"

	vaultHKDFInfo = "aperture-vault-v1-aead"
)

var (
	// ErrVaultLocked is returned when plaintext loaders encounter an encrypted vault file.
	ErrVaultLocked = errors.New("storage: project vault is encrypted and requires a password")

	// ErrVaultAuthFailed is returned on any wrong password, bit-flip, truncation, or header/padding tamper.
	ErrVaultAuthFailed = errors.New("storage: vault authentication failed")

	// ErrEmptyPassword is returned when attempting to seal or open a vault with an empty password.
	ErrEmptyPassword = errors.New("storage: vault password must not be empty")

	// ErrVaultPayloadTooLarge is returned when the serialized project exceeds VaultMaxBucketSize.
	ErrVaultPayloadTooLarge = errors.New("storage: project payload exceeds maximum vault bucket size")
)

// VaultHeader holds the unencrypted but AAD-authenticated metadata prefix of a vault blob.
type VaultHeader struct {
	Version    uint16
	KDFID      uint16
	Iterations uint32
	BucketSize uint32
	Salt       [VaultSaltSize]byte
	Nonce      [VaultNonceSize]byte
}

// ProjectBundle contains the complete state of an Aperture project serialized
// inside a single encrypted vault payload (or single-file plaintext project).
type ProjectBundle struct {
	Schema   string                   `json:"schema"`
	Manifest ProjectManifest          `json:"manifest"`
	Aircraft *model.AircraftModel     `json:"aircraft"`
	Hardware *hardware.HardwareLayout `json:"hardware,omitempty"`
	Livery   *livery.LiverySpec       `json:"livery,omitempty"`
	Settings map[string]string        `json:"settings,omitempty"`
	SavedAt  time.Time                `json:"saved_at,omitempty"`
}

// IsEncryptedVault reports whether data begins with the Aperture encrypted vault magic bytes.
func IsEncryptedVault(data []byte) bool {
	if len(data) < len(VaultMagic) {
		return false
	}
	return subtle.ConstantTimeCompare(data[:len(VaultMagic)], []byte(VaultMagic)) == 1
}

// IsEncryptedVaultFile reports whether path is a regular file beginning with the vault magic.
// Directories return (false, nil).
func IsEncryptedVaultFile(path string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if fi.IsDir() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var hdr [len(VaultMagic)]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		return false, err
	}
	return IsEncryptedVault(hdr[:n]), nil
}

// ParseVaultHeader validates and decodes the 64-byte vault header without decrypting.
// Useful for server-side opaque validation of bucket size and format integrity.
func ParseVaultHeader(blob []byte) (VaultHeader, error) {
	return parseVaultHeaderWithMinIter(blob, VaultMinIterations)
}

func parseVaultHeaderWithMinIter(blob []byte, minIter uint32) (VaultHeader, error) {
	if len(blob) < VaultHeaderSize+VaultGCMTagSize || len(blob) > VaultMaxFileSize {
		return VaultHeader{}, ErrVaultAuthFailed
	}
	if !IsEncryptedVault(blob[:len(VaultMagic)]) {
		return VaultHeader{}, ErrVaultAuthFailed
	}

	version := binary.BigEndian.Uint16(blob[8:10])
	kdfID := binary.BigEndian.Uint16(blob[10:12])
	iterations := binary.BigEndian.Uint32(blob[12:16])
	bucketSize := binary.BigEndian.Uint32(blob[16:20])

	if version != VaultVersion || kdfID != VaultKDFPBKDF2SHA512HKDF {
		return VaultHeader{}, ErrVaultAuthFailed
	}
	if iterations < minIter || iterations > VaultMaxIterations {
		return VaultHeader{}, ErrVaultAuthFailed
	}
	if !isValidBucketSize(bucketSize) {
		return VaultHeader{}, ErrVaultAuthFailed
	}
	expectedLen := VaultHeaderSize + int(bucketSize) + VaultGCMTagSize
	if len(blob) != expectedLen {
		return VaultHeader{}, ErrVaultAuthFailed
	}

	var h VaultHeader
	h.Version = version
	h.KDFID = kdfID
	h.Iterations = iterations
	h.BucketSize = bucketSize
	copy(h.Salt[:], blob[20:52])
	copy(h.Nonce[:], blob[52:64])
	return h, nil
}

func isValidBucketSize(sz uint32) bool {
	if sz < VaultMinBucketSize || sz > VaultMaxBucketSize {
		return false
	}
	return sz&(sz-1) == 0
}

func selectBucketSize(payloadLen int) (uint32, error) {
	if payloadLen < 0 {
		return 0, ErrVaultPayloadTooLarge
	}
	needed := uint64(payloadLen) + 4
	if needed > uint64(VaultMaxBucketSize) {
		return 0, ErrVaultPayloadTooLarge
	}
	bucket := VaultMinBucketSize
	for uint64(bucket) < needed {
		bucket <<= 1
	}
	return bucket, nil
}

func validatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return ErrEmptyPassword
	}
	return nil
}

// SealVault encrypts plaintext into a self-contained, pattern-free, bucket-padded
// AES-256-GCM vault blob using PBKDF2-HMAC-SHA512 (600,000 iterations) + HKDF-SHA512.
func SealVault(plaintext []byte, password string) ([]byte, error) {
	return sealVaultWithIterations(plaintext, password, VaultDefaultIterations, VaultMinIterations)
}

func sealVaultWithIterations(plaintext []byte, password string, iterations, minIter uint32) ([]byte, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	if iterations < minIter || iterations > VaultMaxIterations {
		return nil, fmt.Errorf("storage: invalid vault kdf iterations %d", iterations)
	}
	bucketSize, err := selectBucketSize(len(plaintext))
	if err != nil {
		return nil, err
	}

	var salt [VaultSaltSize]byte
	if _, err := io.ReadFull(rand.Reader, salt[:]); err != nil {
		return nil, fmt.Errorf("storage: generate salt: %w", err)
	}
	var nonce [VaultNonceSize]byte
	if _, err := io.ReadFull(rand.Reader, nonce[:]); err != nil {
		return nil, fmt.Errorf("storage: generate nonce: %w", err)
	}

	masterKey, err := pbkdf2.Key(sha512.New, password, salt[:], int(iterations), 32)
	if err != nil {
		return nil, fmt.Errorf("storage: derive master key: %w", err)
	}
	defer clear(masterKey)

	aeadKey, err := hkdf.Key(sha512.New, masterKey, salt[:], vaultHKDFInfo, 32)
	if err != nil {
		return nil, fmt.Errorf("storage: derive aead key: %w", err)
	}
	defer clear(aeadKey)

	block, err := aes.NewCipher(aeadKey)
	if err != nil {
		return nil, fmt.Errorf("storage: aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("storage: aes-gcm: %w", err)
	}

	// Build 64-byte AAD header.
	header := make([]byte, VaultHeaderSize)
	copy(header[0:8], VaultMagic)
	binary.BigEndian.PutUint16(header[8:10], VaultVersion)
	binary.BigEndian.PutUint16(header[10:12], VaultKDFPBKDF2SHA512HKDF)
	binary.BigEndian.PutUint32(header[12:16], iterations)
	binary.BigEndian.PutUint32(header[16:20], bucketSize)
	copy(header[20:52], salt[:])
	copy(header[52:64], nonce[:])

	// Build bucket-padded plaintext: [uint32 payloadLen][plaintext][CSPRNG random padding].
	padded := make([]byte, int(bucketSize))
	defer clear(padded)
	binary.BigEndian.PutUint32(padded[0:4], uint32(len(plaintext)))
	copy(padded[4:4+len(plaintext)], plaintext)
	if padStart := 4 + len(plaintext); padStart < len(padded) {
		if _, err := io.ReadFull(rand.Reader, padded[padStart:]); err != nil {
			return nil, fmt.Errorf("storage: generate padding: %w", err)
		}
	}

	out := make([]byte, VaultHeaderSize, VaultHeaderSize+int(bucketSize)+gcm.Overhead())
	copy(out, header)
	out = gcm.Seal(out, nonce[:], padded, header)
	return out, nil
}

// OpenVault authenticates and decrypts a vault blob sealed with SealVault.
// Any wrong password, header tamper, bit-flip, truncation, or invalid padding
// returns the generic ErrVaultAuthFailed to prevent oracle leakage.
func OpenVault(blob []byte, password string) ([]byte, error) {
	return openVaultWithMinIter(blob, password, VaultMinIterations)
}

func openVaultWithMinIter(blob []byte, password string, minIter uint32) ([]byte, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hdr, err := parseVaultHeaderWithMinIter(blob, minIter)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}

	masterKey, err := pbkdf2.Key(sha512.New, password, hdr.Salt[:], int(hdr.Iterations), 32)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}
	defer clear(masterKey)

	aeadKey, err := hkdf.Key(sha512.New, masterKey, hdr.Salt[:], vaultHKDFInfo, 32)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}
	defer clear(aeadKey)

	block, err := aes.NewCipher(aeadKey)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}

	aad := blob[:VaultHeaderSize]
	ciphertext := blob[VaultHeaderSize:]
	if len(ciphertext) != int(hdr.BucketSize)+gcm.Overhead() {
		return nil, ErrVaultAuthFailed
	}

	padded, err := gcm.Open(nil, hdr.Nonce[:], ciphertext, aad)
	if err != nil {
		return nil, ErrVaultAuthFailed
	}
	defer clear(padded)

	if len(padded) != int(hdr.BucketSize) || len(padded) < 4 {
		return nil, ErrVaultAuthFailed
	}
	payloadLen := binary.BigEndian.Uint32(padded[0:4])
	if uint64(payloadLen) > uint64(hdr.BucketSize)-4 {
		return nil, ErrVaultAuthFailed
	}

	plain := make([]byte, payloadLen)
	copy(plain, padded[4:4+payloadLen])
	return plain, nil
}

// MarshalProjectBundle prepares and serializes a ProjectBundle to JSON bytes.
func MarshalProjectBundle(proj *ProjectBundle) ([]byte, error) {
	if proj == nil || proj.Aircraft == nil {
		return nil, errors.New("storage: nil project bundle or aircraft model")
	}
	if err := proj.Aircraft.Finalize(); err != nil {
		return nil, fmt.Errorf("storage: finalize aircraft: %w", err)
	}

	bundle := *proj
	if bundle.Schema == "" {
		bundle.Schema = SchemaProjectBundle
	}
	if bundle.Manifest.Schema == "" {
		bundle.Manifest.Schema = model.SchemaProject
	}
	if bundle.Manifest.AircraftFile == "" {
		bundle.Manifest.AircraftFile = "aircraft.json"
	}
	if bundle.Manifest.Name == "" {
		bundle.Manifest.Name = bundle.Aircraft.Meta.Name
	}
	bundle.Manifest.ActiveRev = bundle.Aircraft.Revision
	if bundle.SavedAt.IsZero() {
		bundle.SavedAt = time.Now().UTC()
	}

	return json.Marshal(&bundle)
}

// UnmarshalProjectBundle parses and validates a serialized ProjectBundle.
func UnmarshalProjectBundle(raw []byte) (*ProjectBundle, error) {
	var bundle ProjectBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, fmt.Errorf("storage: parse project bundle: %w", err)
	}
	if bundle.Schema != "" && bundle.Schema != SchemaProjectBundle {
		return nil, fmt.Errorf("storage: unsupported project bundle schema %q", bundle.Schema)
	}
	if bundle.Aircraft == nil {
		return nil, errors.New("storage: project bundle missing aircraft model")
	}
	if bundle.Aircraft.Schema == "" {
		bundle.Aircraft.Schema = model.SchemaAircraft
	}
	if bundle.Aircraft.Schema != model.SchemaAircraft {
		return nil, fmt.Errorf("storage: unsupported aircraft schema %q", bundle.Aircraft.Schema)
	}
	computed, err := bundle.Aircraft.ComputeRevision()
	if err != nil {
		return nil, err
	}
	if bundle.Aircraft.Revision != "" && bundle.Aircraft.Revision != computed {
		return nil, fmt.Errorf("storage: revision mismatch: bundle has %s, computed %s", bundle.Aircraft.Revision, computed)
	}
	bundle.Aircraft.Revision = computed
	if bundle.Manifest.ActiveRev == "" {
		bundle.Manifest.ActiveRev = computed
	}
	return &bundle, nil
}

// SealProjectBundle encrypts a full ProjectBundle into an opaque vault blob.
func SealProjectBundle(proj *ProjectBundle, password string) ([]byte, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return SealVault(raw, password)
}

// OpenProjectBundle decrypts and validates a ProjectBundle from an opaque vault blob.
func OpenProjectBundle(blob []byte, password string) (*ProjectBundle, error) {
	plain, err := OpenVault(blob, password)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// SealProjectBundleWithSecret encrypts proj using a guarded off-heap SecretBuf
// without allocating a heap copy of the password string.
func SealProjectBundleWithSecret(proj *ProjectBundle, secret *SecretBuf) ([]byte, error) {
	if secret == nil {
		return nil, ErrEmptyPassword
	}
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return nil, err
	}
	defer clear(raw)

	var blob []byte
	err = secret.WithBytes(func(pw []byte) error {
		if len(pw) == 0 {
			return ErrEmptyPassword
		}
		pwStr := unsafe.String(&pw[0], len(pw))
		var sealErr error
		blob, sealErr = SealVault(raw, pwStr)
		return sealErr
	})
	if err != nil {
		return nil, err
	}
	return blob, nil
}

// SaveProjectEncryptedWithSecret seals proj using secret and atomically writes it with 0600 permissions.
func SaveProjectEncryptedWithSecret(path string, proj *ProjectBundle, secret *SecretBuf) error {
	blob, err := SealProjectBundleWithSecret(proj, secret)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, blob, 0o600)
}

// OpenProjectBundleWithSecret decrypts a vault blob using a guarded off-heap SecretBuf.
func OpenProjectBundleWithSecret(blob []byte, secret *SecretBuf) (*ProjectBundle, error) {
	if secret == nil {
		return nil, ErrEmptyPassword
	}
	var plain []byte
	err := secret.WithBytes(func(pw []byte) error {
		if len(pw) == 0 {
			return ErrEmptyPassword
		}
		pwStr := unsafe.String(&pw[0], len(pw))
		var openErr error
		plain, openErr = OpenVault(blob, pwStr)
		return openErr
	})
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// LoadProjectEncryptedWithSecret reads an encrypted .aperture vault file with strict
// size bounds (VaultMaxFileSize) and decrypts it using a guarded off-heap SecretBuf.
func LoadProjectEncryptedWithSecret(path string, secret *SecretBuf) (*ProjectBundle, error) {
	if secret == nil || secret.Destroyed() || secret.Len() == 0 {
		return nil, ErrEmptyPassword
	}
	blob, err := readBoundedFile(path, VaultMaxFileSize)
	if err != nil {
		return nil, err
	}
	return OpenProjectBundleWithSecret(blob, secret)
}

// SaveProjectEncrypted seals proj with password and atomically writes it to path with 0600 permissions.
func SaveProjectEncrypted(path string, proj *ProjectBundle, password string) error {
	blob, err := SealProjectBundle(proj, password)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, blob, 0o600)
}

// LoadProjectEncrypted reads an encrypted .aperture vault file and decrypts it with password.
func LoadProjectEncrypted(path string, password string) (*ProjectBundle, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	blob, err := readBoundedFile(path, VaultMaxFileSize)
	if err != nil {
		return nil, err
	}
	return OpenProjectBundle(blob, password)
}

// SaveProjectBundleFile writes an unencrypted single-file .aperture ProjectBundle atomically.
func SaveProjectBundleFile(path string, proj *ProjectBundle) error {
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return atomicWriteFile(path, raw, 0o644)
}

// LoadProjectBundleFile reads an unencrypted single-file .aperture ProjectBundle.
// If the file is an encrypted vault, it immediately returns ErrVaultLocked.
func LoadProjectBundleFile(path string) (*ProjectBundle, error) {
	locked, err := IsEncryptedVaultFile(path)
	if err != nil {
		return nil, err
	}
	if locked {
		return nil, ErrVaultLocked
	}
	raw, err := readBoundedFile(path, VaultMaxFileSize)
	if err != nil {
		return nil, err
	}
	return UnmarshalProjectBundle(raw)
}

func readBoundedFile(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, ErrVaultPayloadTooLarge
	}
	return data, nil
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("storage: mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".aperture-tmp-*")
	if err != nil {
		return fmt.Errorf("storage: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("storage: chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("storage: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("storage: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("storage: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("storage: rename temp file: %w", err)
	}
	cleanup = false
	return nil
}
