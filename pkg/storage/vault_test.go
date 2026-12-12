package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func sampleVaultBundle(name, compName string) *ProjectBundle {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "vault-demo-1",
			Name:           name,
			Classification: "stealth_fighter",
			Description:    "TOP-SECRET-SKUNKWORKS-PAYLOAD-991",
		},
		Ref: model.ReferenceGeom{
			SRef:   42.0,
			BRef:   13.5,
			CRef:   3.4,
			MRCCAD: math3d.Vec3{X: 6.2},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus_0",
					Name: compName,
				},
			},
		},
	}
	liv := livery.DefaultForAircraft(ac)
	return &ProjectBundle{
		Schema: SchemaProjectBundle,
		Manifest: ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         name,
			AircraftFile: "aircraft.json",
			UnitSystem:   "SI",
		},
		Aircraft: ac,
		Hardware: hardware.DefaultLayoutForModel(ac),
		Livery:   &liv,
		Settings: map[string]string{
			"theme":   "dark",
			"shading": "matte",
		},
	}
}

func shannonEntropyBitsPerByte(data []byte) float64 {
	if len(data) == 0 {
		return 0
	}
	var counts [256]int
	for _, b := range data {
		counts[b]++
	}
	total := float64(len(data))
	var ent float64
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / total
		ent -= p * math.Log2(p)
	}
	return ent
}

func TestVaultProductionRoundTripAndZeroLeakage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "classified.aperture")
	password := "Correct-Horse-Battery-Staple-2026!"
	bundle := sampleVaultBundle("Project Blackbird Mk9", "StealthCompositeFuselageAlpha")

	if err := SaveProjectEncrypted(path, bundle, password); err != nil {
		t.Fatalf("SaveProjectEncrypted failed: %v", err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat vault file: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions on encrypted vault, got %04o", perm)
	}

	locked, err := IsEncryptedVaultFile(path)
	if err != nil || !locked {
		t.Fatalf("expected IsEncryptedVaultFile=true, got locked=%v err=%v", locked, err)
	}

	// Plaintext LoadProject MUST reject encrypted vaults immediately with ErrVaultLocked.
	if _, _, err := LoadProject(path); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected LoadProject on encrypted file to return ErrVaultLocked, got %v", err)
	}
	if _, err := LoadAircraftFile(path); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected LoadAircraftFile on encrypted file to return ErrVaultLocked, got %v", err)
	}

	// Inspect raw bytes: verify header, zero plaintext leakage, and high Shannon entropy.
	raw1, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vault file: %v", err)
	}
	hdr, err := ParseVaultHeader(raw1)
	if err != nil {
		t.Fatalf("ParseVaultHeader failed: %v", err)
	}
	if hdr.Iterations != VaultDefaultIterations {
		t.Fatalf("expected default iterations %d, got %d", VaultDefaultIterations, hdr.Iterations)
	}
	if hdr.BucketSize != VaultMinBucketSize {
		t.Fatalf("expected 64 KiB bucket for small project, got %d", hdr.BucketSize)
	}

	forbiddenStrings := []string{
		"Project Blackbird Mk9",
		"StealthCompositeFuselageAlpha",
		"TOP-SECRET-SKUNKWORKS-PAYLOAD-991",
		"stealth_fighter",
		"aircraft.json",
		"aperture.bundle.v1",
		password,
		"PK\x03\x04", // No ZIP compression headers
	}
	for _, s := range forbiddenStrings {
		if bytes.Contains(raw1, []byte(s)) {
			t.Fatalf("plaintext string %q leaked into encrypted vault blob", s)
		}
	}

	ciphertext1 := raw1[VaultHeaderSize:]
	ent := shannonEntropyBitsPerByte(ciphertext1)
	if ent <= 7.95 {
		t.Fatalf("expected Shannon entropy > 7.95 bits/byte, got %.4f", ent)
	}

	// Re-encrypt the exact same aircraft with the exact same password:
	// must produce completely different salt, nonce, and 0% identical 16-byte ciphertext blocks.
	path2 := filepath.Join(dir, "classified_second.aperture")
	if err := SaveProjectEncrypted(path2, bundle, password); err != nil {
		t.Fatalf("second SaveProjectEncrypted failed: %v", err)
	}
	raw2, err := os.ReadFile(path2)
	if err != nil {
		t.Fatalf("read second vault file: %v", err)
	}
	if len(raw1) != len(raw2) {
		t.Fatalf("expected identical bucket-padded lengths, got %d vs %d", len(raw1), len(raw2))
	}
	hdr2, err := ParseVaultHeader(raw2)
	if err != nil {
		t.Fatalf("ParseVaultHeader(raw2) failed: %v", err)
	}
	if hdr.Salt == hdr2.Salt {
		t.Fatal("fresh per-save salt violated: identical salts across saves")
	}
	if hdr.Nonce == hdr2.Nonce {
		t.Fatal("fresh per-save nonce violated: identical nonces across saves")
	}
	ciphertext2 := raw2[VaultHeaderSize:]
	for off := 0; off+16 <= len(ciphertext1); off += 16 {
		if bytes.Equal(ciphertext1[off:off+16], ciphertext2[off:off+16]) {
			t.Fatalf("IND-CPA violation: identical 16-byte ciphertext block at offset %d", off)
		}
	}

	// Different small aircraft must share the exact same bucket size (length-hiding).
	smallBundle := sampleVaultBundle("Tiny Glider", "Tube")
	blobSmall, err := SealProjectBundle(smallBundle, password)
	if err != nil {
		t.Fatalf("SealProjectBundle(small) failed: %v", err)
	}
	if len(blobSmall) != len(raw1) {
		t.Fatalf("length-hiding violated: small=%d vs larger=%d", len(blobSmall), len(raw1))
	}

	// Decrypt and verify full round-trip fidelity.
	loaded, err := LoadProjectEncrypted(path, password)
	if err != nil {
		t.Fatalf("LoadProjectEncrypted failed: %v", err)
	}
	if loaded.Manifest.Name != bundle.Manifest.Name {
		t.Fatalf("manifest name mismatch: got %q want %q", loaded.Manifest.Name, bundle.Manifest.Name)
	}
	if loaded.Aircraft.Revision != bundle.Aircraft.Revision {
		t.Fatalf("revision mismatch: got %s want %s", loaded.Aircraft.Revision, bundle.Aircraft.Revision)
	}
	if loaded.Settings["shading"] != "matte" {
		t.Fatalf("settings mismatch: %+v", loaded.Settings)
	}
	if loaded.Hardware == nil || loaded.Livery == nil {
		t.Fatalf("expected hardware and livery preserved in encrypted bundle")
	}

	// Wrong password must return ErrVaultAuthFailed.
	if _, err := LoadProjectEncrypted(path, "wrong-password-123"); !errors.Is(err, ErrVaultAuthFailed) {
		t.Fatalf("expected ErrVaultAuthFailed for wrong password, got %v", err)
	}
}

func TestVaultEmptyPasswordAndMinIterationFloor(t *testing.T) {
	for _, badPass := range []string{"", " ", "\t\n  "} {
		if _, err := SealVault([]byte("hello"), badPass); !errors.Is(err, ErrEmptyPassword) {
			t.Fatalf("SealVault(%q): expected ErrEmptyPassword, got %v", badPass, err)
		}
		if _, err := OpenVault(make([]byte, 128), badPass); !errors.Is(err, ErrEmptyPassword) {
			t.Fatalf("OpenVault(%q): expected ErrEmptyPassword, got %v", badPass, err)
		}
	}

	// Public OpenVault must reject any forged vault claiming iterations < 600,000.
	weakBlob, err := sealVaultWithIterations([]byte("secret"), "pass123", 1000, 1000)
	if err != nil {
		t.Fatalf("sealVaultWithIterations: %v", err)
	}
	if _, err := OpenVault(weakBlob, "pass123"); !errors.Is(err, ErrVaultAuthFailed) {
		t.Fatalf("expected public OpenVault to reject weak iteration count, got %v", err)
	}
}

func TestVaultTamperEveryHeaderCiphertextAndTagBit(t *testing.T) {
	const testIter = 200
	password := "tamper-test-password"
	payload := []byte(`{"aircraft":"f16","secret":true}`)

	blob, err := sealVaultWithIterations(payload, password, testIter, testIter)
	if err != nil {
		t.Fatalf("sealVaultWithIterations: %v", err)
	}

	// Sanity check valid open.
	plain, err := openVaultWithMinIter(blob, password, testIter)
	if err != nil || !bytes.Equal(plain, payload) {
		t.Fatalf("valid open failed: err=%v", err)
	}

	// Flip every single bit of the 64-byte AAD header.
	for byteIdx := range VaultHeaderSize {
		for bit := range 8 {
			mut := append([]byte(nil), blob...)
			mut[byteIdx] ^= 1 << bit
			if _, err := openVaultWithMinIter(mut, password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
				t.Fatalf("header flip byte=%d bit=%d: expected ErrVaultAuthFailed, got %v", byteIdx, bit, err)
			}
		}
	}

	// Flip representative ciphertext bits across the entire bucket (start, middle, end).
	ctStart := VaultHeaderSize
	ctEnd := len(blob) - VaultGCMTagSize
	sampleOffsets := []int{ctStart, ctStart + 1, ctStart + 3, ctStart + 16, (ctStart + ctEnd) / 2, ctEnd - 1}
	for _, off := range sampleOffsets {
		for bit := range 8 {
			mut := append([]byte(nil), blob...)
			mut[off] ^= 1 << bit
			if _, err := openVaultWithMinIter(mut, password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
				t.Fatalf("ciphertext flip off=%d bit=%d: expected ErrVaultAuthFailed, got %v", off, bit, err)
			}
		}
	}

	// Flip every single bit of the 16-byte GCM authentication tag.
	for byteIdx := ctEnd; byteIdx < len(blob); byteIdx++ {
		for bit := range 8 {
			mut := append([]byte(nil), blob...)
			mut[byteIdx] ^= 1 << bit
			if _, err := openVaultWithMinIter(mut, password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
				t.Fatalf("tag flip byte=%d bit=%d: expected ErrVaultAuthFailed, got %v", byteIdx-ctEnd, bit, err)
			}
		}
	}

	// Truncation and extension must fail with ErrVaultAuthFailed.
	if _, err := openVaultWithMinIter(blob[:len(blob)-1], password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
		t.Fatalf("truncated blob: expected ErrVaultAuthFailed, got %v", err)
	}
	if _, err := openVaultWithMinIter(append(append([]byte(nil), blob...), 0x00), password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
		t.Fatalf("extended blob: expected ErrVaultAuthFailed, got %v", err)
	}

	// Non-power-of-two bucket size in header must fail with ErrVaultAuthFailed.
	badBucket := append([]byte(nil), blob...)
	binary.BigEndian.PutUint32(badBucket[16:20], VaultMinBucketSize+123)
	if _, err := openVaultWithMinIter(badBucket, password, testIter); !errors.Is(err, ErrVaultAuthFailed) {
		t.Fatalf("bad bucket size: expected ErrVaultAuthFailed, got %v", err)
	}
}

func TestVaultBucketSizing(t *testing.T) {
	cases := []struct {
		payloadLen int
		wantBucket uint32
	}{
		{0, 64 * 1024},
		{1024, 64 * 1024},
		{64*1024 - 4, 64 * 1024},
		{64*1024 - 3, 128 * 1024},
		{128*1024 - 4, 128 * 1024},
		{128*1024 - 3, 256 * 1024},
	}
	for _, tc := range cases {
		got, err := selectBucketSize(tc.payloadLen)
		if err != nil {
			t.Fatalf("selectBucketSize(%d): unexpected err %v", tc.payloadLen, err)
		}
		if got != tc.wantBucket {
			t.Fatalf("selectBucketSize(%d): got %d want %d", tc.payloadLen, got, tc.wantBucket)
		}
	}
	if _, err := selectBucketSize(int(VaultMaxBucketSize)); !errors.Is(err, ErrVaultPayloadTooLarge) {
		t.Fatalf("expected ErrVaultPayloadTooLarge for payload=%d, got %v", VaultMaxBucketSize, err)
	}
}
