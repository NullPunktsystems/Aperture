package storage

import (
	"errors"
	"fmt"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vault"
)

const (
	// VaultMagic identifies an Aperture v1 zero-knowledge encrypted vault file.
	VaultMagic = "APTVLT01"

	// VaultVersion is the binary header format version.
	VaultVersion = vault.Version

	// VaultKDFPBKDF2SHA512HKDF identifies PBKDF2-HMAC-SHA512 -> HKDF-SHA512.
	VaultKDFPBKDF2SHA512HKDF = vault.KDFPBKDF2SHA512HKDF

	// VaultDefaultIterations is the production PBKDF2-HMAC-SHA512 iteration count (OWASP 2024+).
	VaultDefaultIterations = vault.DefaultIterations

	// VaultMinIterations is the minimum PBKDF2 iteration count enforced by the public API.
	VaultMinIterations = vault.MinIterations

	// VaultMaxIterations caps KDF work on untrusted files to prevent CPU DoS.
	VaultMaxIterations = vault.MaxIterations

	// VaultHeaderSize is the fixed authenticated binary header length in bytes.
	VaultHeaderSize = vault.HeaderSize

	// VaultSaltSize is the per-save CSPRNG salt length in bytes.
	VaultSaltSize = vault.SaltSize

	// VaultNonceSize is the standard AES-256-GCM nonce length in bytes.
	VaultNonceSize = vault.NonceSize

	// VaultGCMTagSize is the AES-256-GCM authentication tag length in bytes.
	VaultGCMTagSize = vault.GCMTagSize

	// VaultMinBucketSize is the smallest power-of-two padded payload bucket (64 KiB).
	VaultMinBucketSize = vault.MinBucketSize

	// VaultMaxBucketSize is the maximum power-of-two padded payload bucket (64 MiB).
	VaultMaxBucketSize = vault.MaxBucketSize

	// VaultMaxFileSize is the maximum accepted encrypted vault blob size on disk or over the wire.
	VaultMaxFileSize = vault.MaxFileSize

	// SchemaProjectBundle identifies a full serialized Aperture project bundle.
	SchemaProjectBundle = "aperture.bundle.v1"

	vaultHKDFInfo = "aperture-vault-v1-aead"
)

var (
	// ErrVaultLocked is returned when plaintext loaders encounter an encrypted vault file.
	ErrVaultLocked = vault.ErrLocked

	// ErrVaultAuthFailed is returned on any wrong password, bit-flip, truncation, or header/padding tamper.
	ErrVaultAuthFailed = vault.ErrAuthFailed

	// ErrEmptyPassword is returned when attempting to seal or open a vault with an empty password.
	ErrEmptyPassword = vault.ErrEmptyPassword

	// ErrVaultPayloadTooLarge is returned when the serialized project exceeds VaultMaxBucketSize.
	ErrVaultPayloadTooLarge = vault.ErrPayloadTooLarge

	apertureVaultFormat = mustApertureVaultFormat()
)

func mustApertureVaultFormat() vault.Format {
	f, err := vault.NewFormat(VaultMagic, vaultHKDFInfo, VaultMinIterations)
	if err != nil {
		panic(err)
	}
	return f
}

type (
	// VaultHeader holds the unencrypted but AAD-authenticated metadata prefix of a vault blob.
	VaultHeader = vault.Header

	// HardeningStatus reports process-level memory hardening results.
	HardeningStatus = vault.HardeningStatus

	// SecretBuf holds sensitive key/password material in guarded off-heap memory.
	SecretBuf = vault.SecretBuf
)

// HardenProcessMemory applies OS-level process memory hardening (PR_SET_DUMPABLE=0, RLIMIT_CORE=0).
func HardenProcessMemory() HardeningStatus { return vault.HardenProcessMemory() }

// ProcessDumpable returns the current OS process dumpable flag.
func ProcessDumpable() (int, error) { return vault.ProcessDumpable() }

// CoreDumpLimit returns the current soft and hard core-dump resource limits.
func CoreDumpLimit() (uint64, uint64, error) { return vault.CoreDumpLimit() }

// NewSecretBuf allocates a guarded off-heap SecretBuf initialized from data.
func NewSecretBuf(data []byte) (*SecretBuf, error) { return vault.NewSecretBuf(data) }

// NewSecretBufFromString allocates a guarded off-heap SecretBuf initialized from s.
func NewSecretBufFromString(s string) (*SecretBuf, error) { return vault.NewSecretBufFromString(s) }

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
	return apertureVaultFormat.IsEncrypted(data)
}

// IsEncryptedVaultFile reports whether path is a regular file beginning with the vault magic.
func IsEncryptedVaultFile(path string) (bool, error) {
	return apertureVaultFormat.IsEncryptedFile(path)
}

// ParseVaultHeader validates and decodes the 64-byte vault header without decrypting.
func ParseVaultHeader(blob []byte) (VaultHeader, error) {
	return apertureVaultFormat.ParseHeader(blob)
}

// SealVault encrypts plaintext into a self-contained, pattern-free, bucket-padded
// AES-256-GCM vault blob using PBKDF2-HMAC-SHA512 (600,000 iterations) + HKDF-SHA512.
func SealVault(plaintext []byte, password string) ([]byte, error) {
	return apertureVaultFormat.Seal(plaintext, password)
}

// OpenVault authenticates and decrypts a vault blob sealed with SealVault.
func OpenVault(blob []byte, password string) ([]byte, error) {
	return apertureVaultFormat.Open(blob, password)
}

func sealVaultWithIterations(plaintext []byte, password string, iterations, minIter uint32) ([]byte, error) {
	f, err := vault.NewFormat(VaultMagic, vaultHKDFInfo, minIter)
	if err != nil {
		return nil, err
	}
	return f.SealWithIterations(plaintext, password, iterations)
}

func openVaultWithMinIter(blob []byte, password string, minIter uint32) ([]byte, error) {
	f, err := vault.NewFormat(VaultMagic, vaultHKDFInfo, minIter)
	if err != nil {
		return nil, err
	}
	return f.Open(blob, password)
}

func readBoundedFile(path string, maxBytes int) ([]byte, error) {
	return vault.ReadFileBounded(path, maxBytes)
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

	return fastjson.Marshal(&bundle)
}

const maxProjectBundleBytes = 64 << 20 // 64 MiB safety cap (CWE-770)

// UnmarshalProjectBundle parses and validates a serialized ProjectBundle.
func UnmarshalProjectBundle(raw []byte) (*ProjectBundle, error) {
	if len(raw) == 0 {
		return nil, errors.New("storage: empty project bundle")
	}
	if len(raw) > maxProjectBundleBytes {
		return nil, fmt.Errorf("storage: project bundle size %d exceeds %d byte limit", len(raw), maxProjectBundleBytes)
	}
	var bundle ProjectBundle
	if err := fastjson.Unmarshal(raw, &bundle); err != nil {
		return nil, fmt.Errorf("storage: parse project bundle: %w", err)
	}
	if bundle.Schema != "" && bundle.Schema != SchemaProjectBundle {
		return nil, fmt.Errorf("storage: unsupported project bundle schema %q", bundle.Schema)
	}
	if bundle.Manifest.AircraftFile != "" {
		if _, err := resolveProjectFile(".", bundle.Manifest.AircraftFile); err != nil {
			return nil, fmt.Errorf("storage: invalid manifest aircraft_file: %w", err)
		}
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
	if err := vault.ValidatePassword(password); err != nil {
		return nil, err
	}
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return apertureVaultFormat.Seal(raw, password)
}

// OpenProjectBundle decrypts and validates a ProjectBundle from an opaque vault blob.
func OpenProjectBundle(blob []byte, password string) (*ProjectBundle, error) {
	plain, err := apertureVaultFormat.Open(blob, password)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// SealProjectBundleWithSecret encrypts proj using a guarded off-heap SecretBuf.
func SealProjectBundleWithSecret(proj *ProjectBundle, secret *SecretBuf) ([]byte, error) {
	if secret == nil {
		return nil, ErrEmptyPassword
	}
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return apertureVaultFormat.SealWithSecret(raw, secret)
}

// SaveProjectEncryptedWithSecret seals proj using secret and atomically writes it with 0600 permissions.
func SaveProjectEncryptedWithSecret(path string, proj *ProjectBundle, secret *SecretBuf) error {
	blob, err := SealProjectBundleWithSecret(proj, secret)
	if err != nil {
		return err
	}
	return vault.WriteFileAtomic(path, blob, 0o600)
}

// OpenProjectBundleWithSecret decrypts a vault blob using a guarded off-heap SecretBuf.
func OpenProjectBundleWithSecret(blob []byte, secret *SecretBuf) (*ProjectBundle, error) {
	plain, err := apertureVaultFormat.OpenWithSecret(blob, secret)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// LoadProjectEncryptedWithSecret reads an encrypted .aperture vault file with strict
// size bounds (VaultMaxFileSize) and decrypts it using a guarded off-heap SecretBuf.
func LoadProjectEncryptedWithSecret(path string, secret *SecretBuf) (*ProjectBundle, error) {
	plain, err := apertureVaultFormat.OpenFileWithSecret(path, secret)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// SaveProjectEncrypted seals proj with password and atomically writes it to path with 0600 permissions.
func SaveProjectEncrypted(path string, proj *ProjectBundle, password string) error {
	blob, err := SealProjectBundle(proj, password)
	if err != nil {
		return err
	}
	return vault.WriteFileAtomic(path, blob, 0o600)
}

// LoadProjectEncrypted reads an encrypted .aperture vault file and decrypts it with password.
func LoadProjectEncrypted(path string, password string) (*ProjectBundle, error) {
	plain, err := apertureVaultFormat.OpenFile(path, password)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return UnmarshalProjectBundle(plain)
}

// SaveProjectBundleFile writes an unencrypted single-file .aperture ProjectBundle atomically.
func SaveProjectBundleFile(path string, proj *ProjectBundle) error {
	raw, err := MarshalProjectBundle(proj)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return vault.WriteFileAtomic(path, raw, 0o644)
}

// LoadProjectBundleFile reads an unencrypted single-file .aperture ProjectBundle.
// If the file is an encrypted vault, it immediately returns ErrVaultLocked.
func LoadProjectBundleFile(path string) (*ProjectBundle, error) {
	raw, err := vault.ReadFileBounded(path, VaultMaxFileSize)
	if err != nil {
		return nil, err
	}
	if IsEncryptedVault(raw) {
		return nil, ErrVaultLocked
	}
	return UnmarshalProjectBundle(raw)
}
