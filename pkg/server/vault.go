package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cinderflaer/aperture/pkg/storage"
)

const (
	maxVaultBodyBytes         = 24 << 20
	defaultMaxVaultsPerUser   = 64
	defaultMaxTotalVaultBytes = 512 << 20
)

type vaultDiskMeta struct {
	VaultID    string    `json:"vault_id"`
	OwnerID    string    `json:"owner_id"`
	Revision   int64     `json:"revision"`
	BucketSize uint32    `json:"bucket_size"`
	BlobBytes  int       `json:"blob_bytes"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// BlindVaultSummary holds non-sensitive operational metadata for a stored encrypted vault.
type BlindVaultSummary struct {
	VaultID    string    `json:"vault_id"`
	Revision   int64     `json:"revision"`
	BucketSize uint32    `json:"bucket_size"`
	BlobBytes  int       `json:"blob_bytes"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// BlindVaultRecord stores an opaque client-encrypted vault blob and its revision metadata.
type BlindVaultRecord struct {
	VaultID    string    `json:"vault_id"`
	OwnerID    string    `json:"-"`
	Revision   int64     `json:"revision"`
	BucketSize uint32    `json:"bucket_size"`
	BlobBytes  int       `json:"blob_bytes"`
	Ciphertext []byte    `json:"ciphertext,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// CreateBlindVaultRequest is the payload for POST /api/v1/vaults.
type CreateBlindVaultRequest struct {
	Ciphertext []byte `json:"ciphertext"`
}

// UpdateBlindVaultRequest is the payload for PUT /api/v1/vaults/{id}.
type UpdateBlindVaultRequest struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Ciphertext       []byte `json:"ciphertext"`
}

func (r *BlindVaultRecord) summary() BlindVaultSummary {
	return BlindVaultSummary{
		VaultID:    r.VaultID,
		Revision:   r.Revision,
		BucketSize: r.BucketSize,
		BlobBytes:  r.BlobBytes,
		UpdatedAt:  r.UpdatedAt,
	}
}

// isValidVaultID reports whether id matches ^vlt_[0-9a-f]{32}$.
func isValidVaultID(id string) bool {
	if len(id) != 36 || !strings.HasPrefix(id, "vlt_") {
		return false
	}
	for i := 4; i < len(id); i++ {
		c := id[i]
		isDigit := c >= '0' && c <= '9'
		isHexLower := c >= 'a' && c <= 'f'
		if !isDigit && !isHexLower {
			return false
		}
	}
	return true
}

func (s *Server) vaultsDir() string {
	return filepath.Join(s.cfg.DataDir, "vaults")
}

func (s *Server) loadPersistedVaults() error {
	if s.cfg.DataDir == "" {
		return nil
	}
	dir := s.vaultsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("server: read vaults dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".vault") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".vault")
		if !isValidVaultID(id) {
			continue
		}

		vaultPath := filepath.Join(dir, entry.Name())
		blob, err := readBoundedVaultFile(vaultPath, storage.VaultMaxFileSize)
		if err != nil {
			continue
		}
		hdr, err := storage.ParseVaultHeader(blob)
		if err != nil {
			continue
		}

		rec := &BlindVaultRecord{
			VaultID:    id,
			Revision:   1,
			BucketSize: hdr.BucketSize,
			BlobBytes:  len(blob),
			Ciphertext: blob,
			UpdatedAt:  time.Now().UTC(),
		}
		if fi, statErr := entry.Info(); statErr == nil {
			rec.UpdatedAt = fi.ModTime().UTC()
		}

		metaPath := filepath.Join(dir, id+".meta.json")
		if rawMeta, metaErr := os.ReadFile(metaPath); metaErr == nil {
			var meta vaultDiskMeta
			if json.Unmarshal(rawMeta, &meta) == nil {
				rec.OwnerID = meta.OwnerID
				if meta.Revision > 0 {
					rec.Revision = meta.Revision
				}
				if !meta.UpdatedAt.IsZero() {
					rec.UpdatedAt = meta.UpdatedAt.UTC()
				}
			}
		}

		s.vaults[id] = rec
	}
	return nil
}

func (s *Server) persistVaultLocked(rec *BlindVaultRecord) error {
	if s.cfg.DataDir == "" || rec == nil {
		return nil
	}
	dir := s.vaultsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("server: create vaults dir: %w", err)
	}

	vaultPath := filepath.Join(dir, rec.VaultID+".vault")
	if err := atomicWriteVaultFile(vaultPath, rec.Ciphertext, 0o600); err != nil {
		return err
	}

	metaBytes, err := json.Marshal(vaultDiskMeta{
		VaultID:    rec.VaultID,
		OwnerID:    rec.OwnerID,
		Revision:   rec.Revision,
		BucketSize: rec.BucketSize,
		BlobBytes:  rec.BlobBytes,
		UpdatedAt:  rec.UpdatedAt,
	})
	if err != nil {
		return fmt.Errorf("server: marshal vault metadata: %w", err)
	}
	metaPath := filepath.Join(dir, rec.VaultID+".meta.json")
	if err := atomicWriteVaultFile(metaPath, metaBytes, 0o600); err != nil {
		return err
	}
	return nil
}

func (s *Server) removePersistedVaultLocked(id string) error {
	if s.cfg.DataDir == "" {
		return nil
	}
	dir := s.vaultsDir()
	var errs []error
	for _, name := range []string{id + ".vault", id + ".meta.json"} {
		err := os.Remove(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Server) handleCreateVault(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot create vaults", sess.User.Role))
		return
	}

	var req CreateBlindVaultRequest
	if err := decodeVaultJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	hdr, err := storage.ParseVaultHeader(req.Ciphertext)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_vault", "ciphertext must be a valid encrypted Aperture vault blob")
		return
	}

	vaultID, err := randomHexToken("vlt_", 16)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "failed to generate vault id")
		return
	}

	rec := &BlindVaultRecord{
		VaultID:    vaultID,
		OwnerID:    sess.User.ID,
		Revision:   1,
		BucketSize: hdr.BucketSize,
		BlobBytes:  len(req.Ciphertext),
		Ciphertext: bytes.Clone(req.Ciphertext),
		UpdatedAt:  time.Now().UTC(),
	}

	s.vaultsMu.Lock()
	userCount, totalBytes := s.vaultUsageLocked(sess.User.ID)
	maxPerUser := s.maxVaultsPerUser()
	maxTotalBytes := s.maxTotalVaultBytes()
	if userCount >= maxPerUser {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusTooManyRequests, "vault_quota_exceeded", fmt.Sprintf("user vault limit (%d) reached", maxPerUser))
		return
	}
	if totalBytes+int64(rec.BlobBytes) > maxTotalBytes {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusInsufficientStorage, "vault_storage_limit", "server vault storage quota exceeded")
		return
	}
	if err := s.persistVaultLocked(rec); err != nil {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusInternalServerError, "persist_failed", "failed to persist vault")
		return
	}
	s.vaults[vaultID] = rec
	s.vaultsMu.Unlock()

	writeJSON(w, http.StatusCreated, BlindVaultRecord{
		VaultID:    rec.VaultID,
		Revision:   rec.Revision,
		BucketSize: rec.BucketSize,
		BlobBytes:  rec.BlobBytes,
		UpdatedAt:  rec.UpdatedAt,
	})
}

func (s *Server) maxVaultsPerUser() int {
	if s.cfg.MaxVaultsPerUser > 0 {
		return s.cfg.MaxVaultsPerUser
	}
	return defaultMaxVaultsPerUser
}

func (s *Server) maxTotalVaultBytes() int64 {
	if s.cfg.MaxTotalVaultBytes > 0 {
		return s.cfg.MaxTotalVaultBytes
	}
	return defaultMaxTotalVaultBytes
}

func (s *Server) vaultUsageLocked(ownerID string) (userCount int, totalBytes int64) {
	for _, rec := range s.vaults {
		totalBytes += int64(rec.BlobBytes)
		if rec.OwnerID == ownerID {
			userCount++
		}
	}
	return userCount, totalBytes
}

func (s *Server) handleListVaults(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.vaultsMu.RLock()
	list := make([]BlindVaultSummary, 0)
	for _, rec := range s.vaults {
		if rec.OwnerID != sess.User.ID {
			continue
		}
		list = append(list, rec.summary())
	}
	s.vaultsMu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if !list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].UpdatedAt.After(list[j].UpdatedAt)
		}
		return list[i].VaultID < list[j].VaultID
	})

	writeJSON(w, http.StatusOK, map[string]any{"vaults": list})
}

func (s *Server) handleGetVault(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	if !isValidVaultID(id) {
		writeAPIError(w, http.StatusBadRequest, "invalid_vault_id", "invalid vault id format")
		return
	}

	s.vaultsMu.RLock()
	rec, ok := s.vaults[id]
	if !ok || rec.OwnerID != sess.User.ID {
		s.vaultsMu.RUnlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("vault %q not found", id))
		return
	}
	out := BlindVaultRecord{
		VaultID:    rec.VaultID,
		Revision:   rec.Revision,
		BucketSize: rec.BucketSize,
		BlobBytes:  rec.BlobBytes,
		Ciphertext: bytes.Clone(rec.Ciphertext),
		UpdatedAt:  rec.UpdatedAt,
	}
	s.vaultsMu.RUnlock()

	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateVault(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot update vaults", sess.User.Role))
		return
	}

	id := r.PathValue("id")
	if !isValidVaultID(id) {
		writeAPIError(w, http.StatusBadRequest, "invalid_vault_id", "invalid vault id format")
		return
	}

	var req UpdateBlindVaultRequest
	if err := decodeVaultJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	hdr, err := storage.ParseVaultHeader(req.Ciphertext)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_vault", "ciphertext must be a valid encrypted Aperture vault blob")
		return
	}

	s.vaultsMu.Lock()
	cur, ok := s.vaults[id]
	if !ok || cur.OwnerID != sess.User.ID {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("vault %q not found", id))
		return
	}
	if req.ExpectedRevision != cur.Revision {
		curRev := cur.Revision
		s.vaultsMu.Unlock()
		writeAPIError(
			w,
			http.StatusConflict,
			"revision_conflict",
			fmt.Sprintf("stale expected_revision %d; current revision is %d", req.ExpectedRevision, curRev),
		)
		return
	}

	_, totalBytes := s.vaultUsageLocked(sess.User.ID)
	netBytes := totalBytes - int64(cur.BlobBytes) + int64(len(req.Ciphertext))
	if netBytes > s.maxTotalVaultBytes() {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusInsufficientStorage, "vault_storage_limit", "server vault storage quota exceeded")
		return
	}

	updated := &BlindVaultRecord{
		VaultID:    id,
		OwnerID:    cur.OwnerID,
		Revision:   cur.Revision + 1,
		BucketSize: hdr.BucketSize,
		BlobBytes:  len(req.Ciphertext),
		Ciphertext: bytes.Clone(req.Ciphertext),
		UpdatedAt:  time.Now().UTC(),
	}
	if err := s.persistVaultLocked(updated); err != nil {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusInternalServerError, "persist_failed", "failed to persist vault")
		return
	}
	s.vaults[id] = updated
	s.vaultsMu.Unlock()

	writeJSON(w, http.StatusOK, BlindVaultRecord{
		VaultID:    updated.VaultID,
		Revision:   updated.Revision,
		BucketSize: updated.BucketSize,
		BlobBytes:  updated.BlobBytes,
		UpdatedAt:  updated.UpdatedAt,
	})
}

func (s *Server) handleDeleteVault(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot delete vaults", sess.User.Role))
		return
	}

	id := r.PathValue("id")
	if !isValidVaultID(id) {
		writeAPIError(w, http.StatusBadRequest, "invalid_vault_id", "invalid vault id format")
		return
	}

	s.vaultsMu.Lock()
	cur, ok := s.vaults[id]
	if !ok || cur.OwnerID != sess.User.ID {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("vault %q not found", id))
		return
	}
	if err := s.removePersistedVaultLocked(id); err != nil {
		s.vaultsMu.Unlock()
		writeAPIError(w, http.StatusInternalServerError, "delete_failed", "failed to remove vault files")
		return
	}
	delete(s.vaults, id)
	s.vaultsMu.Unlock()

	w.WriteHeader(http.StatusNoContent)
}

func decodeVaultJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxVaultBodyBytes))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}

func readBoundedVaultFile(path string, maxBytes int) ([]byte, error) {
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
		return nil, storage.ErrVaultPayloadTooLarge
	}
	return data, nil
}

func atomicWriteVaultFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".vault-tmp-*")
	if err != nil {
		return fmt.Errorf("server: create temp vault file: %w", err)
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
		return fmt.Errorf("server: chmod temp vault file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("server: write temp vault file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("server: sync temp vault file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("server: close temp vault file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("server: rename temp vault file: %w", err)
	}
	cleanup = false
	return nil
}
