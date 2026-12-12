package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func TestControllerEncryptedProjectLifecycleAndLockWipe(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	dir := t.TempDir()
	vaultPath := filepath.Join(dir, "classified-jet.aperture")
	pass := "Super-Secret-Aerospace-Pass-2026!"

	if err := ctrl.CreateNewProjectLocal("Classified Jet", "5thgen", vaultPath, true, pass); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}
	if !ctrl.IsProjectEncrypted() || ctrl.ProjectPath != vaultPath || ctrl.IsStartScreenOpen() {
		t.Fatalf("unexpected controller state after create: enc=%v path=%q start=%v", ctrl.IsProjectEncrypted(), ctrl.ProjectPath, ctrl.IsStartScreenOpen())
	}

	// Re-save active project must produce fresh ciphertext (different salt+nonce).
	rawBefore, err := os.ReadFile(vaultPath)
	if err != nil {
		t.Fatalf("read vault before save: %v", err)
	}
	if _, err := ctrl.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("SaveActiveProject: %v", err)
	}
	rawAfter, err := os.ReadFile(vaultPath)
	if err != nil {
		t.Fatalf("read vault after save: %v", err)
	}
	if string(rawBefore) == string(rawAfter) {
		t.Fatal("expected SaveActiveProject to re-seal with fresh salt and nonce")
	}

	// Rotate password.
	newPass := "Rotated-Aerospace-Pass-2027!"
	if err := ctrl.SetOrChangeVaultPassword(context.Background(), newPass); err != nil {
		t.Fatalf("SetOrChangeVaultPassword: %v", err)
	}

	// Lock & return to start must wipe secret, console activity, and reset to blank stub.
	ctrl.LockVaultAndReturnToStart()
	if !ctrl.IsStartScreenOpen() || ctrl.IsProjectEncrypted() || ctrl.ProjectPath != "" {
		t.Fatalf("expected locked/wiped state after LockVaultAndReturnToStart")
	}
	if len(ctrl.Activity) != 0 {
		t.Fatalf("expected console activity cleared on lock, still has %d entries", len(ctrl.Activity))
	}

	// Old password must fail; new password must unlock cleanly.
	if err := ctrl.OpenLocalProject(vaultPath, pass); !errors.Is(err, storage.ErrVaultAuthFailed) {
		t.Fatalf("expected ErrVaultAuthFailed with old password, got %v", err)
	}
	if err := ctrl.OpenLocalProject(vaultPath, newPass); err != nil {
		t.Fatalf("OpenLocalProject with rotated password failed: %v", err)
	}
	if !ctrl.IsProjectEncrypted() || ctrl.ProjectName != "Classified Jet" {
		t.Fatalf("unexpected unlocked state: enc=%v name=%q", ctrl.IsProjectEncrypted(), ctrl.ProjectName)
	}
}
