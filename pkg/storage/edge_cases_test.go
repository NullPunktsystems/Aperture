package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func testAircraftModel(id, name string) *model.AircraftModel {
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: id, Name: name, Classification: "uav"},
		Ref:    model.ReferenceGeom{SRef: 3.0, BRef: 6.0, CRef: 0.5, MRCCAD: math3d.Vec3{X: 1.2}},
	}
}

func TestStorageZeroByteAndCorruptFiles(t *testing.T) {
	dir := t.TempDir()

	// Zero-byte standalone files.
	emptyFile := filepath.Join(dir, "empty.aperture")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	if _, _, err := LoadProject(emptyFile); err == nil {
		t.Error("expected error loading zero-byte single-file project")
	}
	if _, err := LoadAircraftFile(emptyFile); err == nil {
		t.Error("expected error loading zero-byte aircraft file")
	}
	if _, err := LoadProjectBundleFile(emptyFile); err == nil {
		t.Error("expected error loading zero-byte bundle file")
	}
	if _, err := LoadProjectEncrypted(emptyFile, "secret-pass"); err == nil {
		t.Error("expected error loading zero-byte encrypted vault")
	}
	locked, err := IsEncryptedVaultFile(emptyFile)
	if err != nil {
		t.Errorf("IsEncryptedVaultFile on zero-byte file returned unexpected error: %v", err)
	}
	if locked {
		t.Error("zero-byte file should not be reported as encrypted vault")
	}

	// Zero-byte and corrupt workspace directory files.
	projDir := filepath.Join(dir, "bad.aperture")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "project.json"), nil, 0o644); err != nil {
		t.Fatalf("write empty project.json: %v", err)
	}
	if _, _, err := LoadProject(projDir); err == nil {
		t.Error("expected error loading workspace with zero-byte project.json")
	}

	if err := os.WriteFile(filepath.Join(projDir, "project.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt project.json: %v", err)
	}
	if _, _, err := LoadProject(projDir); err == nil {
		t.Error("expected error loading workspace with corrupt project.json")
	}

	// Valid manifest pointing to zero-byte aircraft.json.
	validManifest := ProjectManifest{Schema: model.SchemaProject, Name: "bad", AircraftFile: "aircraft.json"}
	mBytes, err := json.Marshal(validManifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "project.json"), mBytes, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "aircraft.json"), nil, 0o644); err != nil {
		t.Fatalf("write empty aircraft.json: %v", err)
	}
	if _, _, err := LoadProject(projDir); err == nil {
		t.Error("expected error loading workspace with zero-byte aircraft.json")
	}

	// Wrong schema in manifest.
	badSchema := ProjectManifest{Schema: "wrong.schema.v9", Name: "bad", AircraftFile: "aircraft.json"}
	bBytes, err := json.Marshal(badSchema)
	if err != nil {
		t.Fatalf("marshal bad schema manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "project.json"), bBytes, 0o644); err != nil {
		t.Fatalf("write bad schema manifest: %v", err)
	}
	if _, _, err := LoadProject(projDir); err == nil {
		t.Error("expected error loading workspace with unsupported manifest schema")
	}

	// Empty dir path and corrupt bundle bytes.
	if _, _, err := LoadProject(""); err == nil {
		t.Error("expected error loading empty project path")
	}
	if _, err := UnmarshalProjectBundle(nil); err == nil {
		t.Error("expected error unmarshaling nil bundle")
	}
	if _, err := UnmarshalProjectBundle([]byte("{}")); err == nil {
		t.Error("expected error unmarshaling bundle missing aircraft")
	}
	if _, err := UnmarshalProjectBundle([]byte(`{"schema":"aperture.bundle.v99"}`)); err == nil {
		t.Error("expected error unmarshaling bundle with wrong schema")
	}
}

func TestStoragePathTraversalAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "proj.aperture")
	outside := filepath.Join(dir, "outside.json")
	if err := os.WriteFile(outside, []byte(`{}`), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	ac := testAircraftModel("trav-1", "Traversal Test")

	badPaths := []string{
		".",
		"..",
		"../outside.json",
		"sub/../../outside.json",
		"/etc/passwd",
		"sub\\aircraft.json",
		"bad\x00name.json",
		"bad\nname.json",
		"project.json",
	}
	for _, rel := range badPaths {
		if err := SaveProject(projDir, ProjectManifest{AircraftFile: rel}, ac); err == nil {
			t.Errorf("SaveProject accepted invalid AircraftFile %q", rel)
		}
	}

	// Save a valid project, then test LoadProject rejecting traversal manifests.
	if err := SaveProject(projDir, ProjectManifest{Name: "Valid"}, ac); err != nil {
		t.Fatalf("SaveProject valid: %v", err)
	}
	for _, rel := range badPaths {
		if rel == "project.json" {
			continue
		}
		m := ProjectManifest{Schema: model.SchemaProject, Name: "Evil", AircraftFile: rel}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal manifest: %v", err)
		}
		if err := os.WriteFile(filepath.Join(projDir, "project.json"), b, 0o644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
		if _, _, err := LoadProject(projDir); err == nil {
			t.Errorf("LoadProject accepted traversal AircraftFile %q", rel)
		}
	}

	// Symlinked aircraft.json must be rejected.
	symProj := filepath.Join(dir, "sym.aperture")
	if err := os.MkdirAll(symProj, 0o755); err != nil {
		t.Fatalf("mkdir symProj: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(symProj, "aircraft.json")); err != nil {
		t.Fatalf("symlink aircraft.json: %v", err)
	}
	symManifest, err := json.Marshal(ProjectManifest{Schema: model.SchemaProject, Name: "Sym", AircraftFile: "aircraft.json"})
	if err != nil {
		t.Fatalf("marshal sym manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(symProj, "project.json"), symManifest, 0o644); err != nil {
		t.Fatalf("write sym manifest: %v", err)
	}
	if _, _, err := LoadProject(symProj); err == nil {
		t.Error("LoadProject accepted symlinked aircraft.json")
	}

	// Symlinked project.json must be rejected.
	symManifestProj := filepath.Join(dir, "sym_manifest.aperture")
	if err := os.MkdirAll(symManifestProj, 0o755); err != nil {
		t.Fatalf("mkdir symManifestProj: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(symManifestProj, "project.json")); err != nil {
		t.Fatalf("symlink project.json: %v", err)
	}
	if _, _, err := LoadProject(symManifestProj); err == nil {
		t.Error("LoadProject accepted symlinked project.json")
	}
	if err := SaveProject(symManifestProj, ProjectManifest{Name: "Sym"}, ac); err == nil {
		t.Error("SaveProject accepted symlinked project.json")
	}
}

func TestVaultCorruptTruncatedAndWrongPassword(t *testing.T) {
	// Fast iteration count for unit test speed; exercises real AEAD/header/KDF paths.
	const testIter = uint32(1000)
	password := "correct-passphrase-2026" // gitleaks:allow
	payload := []byte(`{"schema":"aperture.bundle.v1","secret":"alpha"}`)

	blob, err := sealVaultWithIterations(payload, password, testIter, testIter)
	if err != nil {
		t.Fatalf("sealVaultWithIterations failed: %v", err)
	}

	// Round-trip succeeds.
	plain, err := openVaultWithMinIter(blob, password, testIter)
	if err != nil {
		t.Fatalf("openVaultWithMinIter failed: %v", err)
	}
	if !bytes.Equal(plain, payload) {
		t.Fatalf("round-trip mismatch: got %q want %q", plain, payload)
	}

	// Empty password rejected.
	if _, err := SealVault(payload, ""); !errors.Is(err, ErrEmptyPassword) {
		t.Errorf("SealVault empty password: got %v, want ErrEmptyPassword", err)
	}
	if _, err := OpenVault(blob, ""); !errors.Is(err, ErrEmptyPassword) {
		t.Errorf("OpenVault empty password: got %v, want ErrEmptyPassword", err)
	}
	if _, err := SealProjectBundleWithSecret(&ProjectBundle{Aircraft: testAircraftModel("s1", "S1")}, nil); !errors.Is(err, ErrEmptyPassword) {
		t.Errorf("SealProjectBundleWithSecret nil secret: got %v, want ErrEmptyPassword", err)
	}
	if _, err := OpenProjectBundleWithSecret(blob, nil); err == nil {
		t.Error("expected error opening vault with nil SecretBuf")
	}

	// Wrong password rejected with ErrVaultAuthFailed.
	if _, err := openVaultWithMinIter(blob, "wrong-passphrase-2026", testIter); !errors.Is(err, ErrVaultAuthFailed) {
		t.Errorf("wrong password: got %v, want ErrVaultAuthFailed", err)
	}

	// Truncated blobs (empty, magic only, partial header, partial ciphertext).
	truncLens := []int{0, 1, len(VaultMagic), VaultHeaderSize - 1, VaultHeaderSize, len(blob) - 1, len(blob) / 2}
	for _, n := range truncLens {
		if n > len(blob) {
			continue
		}
		if _, err := openVaultWithMinIter(blob[:n], password, testIter); err == nil {
			t.Errorf("expected error for truncated vault blob of len %d", n)
		}
	}

	// Bit-flip in header and ciphertext tail.
	for _, idx := range []int{0, VaultHeaderSize - 1, VaultHeaderSize, len(blob) - 1} {
		tampered := append([]byte(nil), blob...)
		tampered[idx] ^= 0xFF
		if _, err := openVaultWithMinIter(tampered, password, testIter); err == nil {
			t.Errorf("expected auth failure for bit-flip at byte %d", idx)
		}
	}

	// ParseVaultHeader rejects short/corrupt inputs.
	if _, err := ParseVaultHeader(nil); err == nil {
		t.Error("expected error parsing nil vault header")
	}
	if _, err := ParseVaultHeader([]byte(VaultMagic)); err == nil {
		t.Error("expected error parsing magic-only vault header")
	}
	if IsEncryptedVault(nil) || IsEncryptedVault([]byte("APT")) {
		t.Error("IsEncryptedVault should be false for nil/short input")
	}
}

func TestVaultBundleRoundTripAndSecretErrors(t *testing.T) {
	dir := t.TempDir()
	ac := testAircraftModel("bundle-1", "Bundle RoundTrip")
	bundle := &ProjectBundle{
		Schema:   SchemaProjectBundle,
		Manifest: ProjectManifest{Name: "Bundle RoundTrip"},
		Aircraft: ac,
	}

	// Plaintext bundle round-trip.
	plainPath := filepath.Join(dir, "plain.aperture")
	if err := SaveProjectBundleFile(plainPath, bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}
	loaded, err := LoadProjectBundleFile(plainPath)
	if err != nil {
		t.Fatalf("LoadProjectBundleFile: %v", err)
	}
	if loaded.Aircraft.Revision != ac.Revision {
		t.Fatalf("revision mismatch: got %s want %s", loaded.Aircraft.Revision, ac.Revision)
	}

	// SecretBuf mismatch check.
	wrongSecret, err := NewSecretBufFromString("wrong-secret-value")
	if err != nil {
		t.Fatalf("NewSecretBufFromString: %v", err)
	}
	defer wrongSecret.Destroy()

	// Nil aircraft / bundle rejected.
	if err := SaveProject(filepath.Join(dir, "nil.aperture"), ProjectManifest{}, nil); err == nil {
		t.Error("expected error saving nil aircraft")
	}
	if _, err := MarshalProjectBundle(nil); err == nil {
		t.Error("expected error marshaling nil bundle")
	}
	if _, err := LoadProjectEncryptedWithSecret(plainPath, wrongSecret); err == nil {
		t.Error("expected error decrypting plaintext bundle as vault")
	}
}

func TestColumnStoreNilAndCorruptStreams(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteColumnStore(nil, &ColumnStore{}); err == nil {
		t.Error("expected error for nil writer in WriteColumnStore")
	}
	if err := WriteColumnStore(&buf, nil); err == nil {
		t.Error("expected error for nil ColumnStore in WriteColumnStore")
	}
	if _, err := ReadColumnStore(nil); err == nil {
		t.Error("expected error for nil reader in ReadColumnStore")
	}
	if _, err := ReadColumnStore(bytes.NewReader(nil)); err == nil {
		t.Error("expected error for zero-byte ColumnStore stream")
	}
	if _, err := ReadColumnStore(bytes.NewReader([]byte("CORRUPT!"))); err == nil {
		t.Error("expected error for corrupt ColumnStore stream")
	}
	if err := ExportCSV(nil, &ColumnStore{}); err == nil {
		t.Error("expected error for nil writer in ExportCSV")
	}
	if err := ExportCSV(&buf, nil); err == nil {
		t.Error("expected error for nil ColumnStore in ExportCSV")
	}
	if err := ExportJSON(nil, &ColumnStore{}); err == nil {
		t.Error("expected error for nil writer in ExportJSON")
	}
	if err := ExportJSON(&buf, nil); err == nil {
		t.Error("expected error for nil ColumnStore in ExportJSON")
	}
	if err := ExportMATLABv5(nil, &ColumnStore{}); err == nil {
		t.Error("expected error for nil writer in ExportMATLABv5")
	}
	if err := ExportMATLABv5(&buf, nil); err == nil {
		t.Error("expected error for nil ColumnStore in ExportMATLABv5")
	}
}
