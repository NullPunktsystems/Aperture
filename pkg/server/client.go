package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cinderflaer/aperture/pkg/storage"
)

// Client is a thread-safe Go thin client for Aperture's HTTP + SSE backend.
// It speaks the exact same protocol to both an integrated singleplayer server
// (127.0.0.1:<port>) and a remote company-hosted enterprise aperture-server.
type Client struct {
	baseURL      string
	httpClient   *http.Client
	streamClient *http.Client

	mu    sync.RWMutex
	token string
	user  *User
}

// NewClient creates a new Aperture Client targeting baseURL (e.g. "http://127.0.0.1:8443").
func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
		streamClient: &http.Client{
			Timeout: 0, // No overall timeout for long-lived SSE streams; governed by ctx.
		},
	}
}

// BaseURL returns the configured server base URL.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// SetToken configures the bearer session token used on authenticated requests.
func (c *Client) SetToken(token string) {
	c.mu.Lock()
	c.token = token
	c.mu.Unlock()
}

// Token returns the current bearer session token.
func (c *Client) Token() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

// Close releases idle HTTP keep-alive connections held by this client.
func (c *Client) Close() {
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
	if c.streamClient != nil {
		c.streamClient.CloseIdleConnections()
	}
}

// Health queries GET /api/v1/health.
func (c *Client) Health(ctx context.Context) (*HealthResponse, error) {
	var out HealthResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/health", nil, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

// Login authenticates with username/password and stores the issued bearer token.
func (c *Client) Login(ctx context.Context, username, password string) (*LoginResponse, error) {
	var out LoginResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/login", LoginRequest{
		Username: username,
		Password: password,
	}, &out, false)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.token = out.Token
	u := out.User
	c.user = &u
	c.mu.Unlock()
	return &out, nil
}

// Me returns the authenticated User profile for the active session.
func (c *Client) Me(ctx context.Context) (*User, error) {
	var out User
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/auth/me", nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// Logout revokes the active session token on the server and clears it locally.
func (c *Client) Logout(ctx context.Context) error {
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/logout", nil, nil, true)
	c.mu.Lock()
	c.token = ""
	c.user = nil
	c.mu.Unlock()
	return err
}

// ListProjects lists all projects hosted on the server.
func (c *Client) ListProjects(ctx context.Context) ([]ProjectSummary, error) {
	var resp struct {
		Projects []ProjectSummary `json:"projects"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/projects", nil, &resp, true); err != nil {
		return nil, err
	}
	return resp.Projects, nil
}

// CreateProject creates a new project room from a template or custom AircraftModel.
func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (*ProjectSnapshot, error) {
	var out ProjectSnapshot
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects", req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSnapshot retrieves the current AircraftModel, RevisionID, and Presence map for projectID.
func (c *Client) GetSnapshot(ctx context.Context, projectID string) (*ProjectSnapshot, error) {
	var out ProjectSnapshot
	path := fmt.Sprintf("/api/v1/projects/%s", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// SubmitCommand submits an optimistic-concurrency CommandEnvelope to projectID.
// If BaseRevision is stale, the returned error is a *ConflictError.
func (c *Client) SubmitCommand(ctx context.Context, projectID string, env CommandEnvelope) (*CommandResult, error) {
	var out CommandResult
	path := fmt.Sprintf("/api/v1/projects/%s/commands", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodPost, path, env, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// Undo reverts the latest revision in projectID.
func (c *Client) Undo(ctx context.Context, projectID string) (*CommandResult, error) {
	var out CommandResult
	path := fmt.Sprintf("/api/v1/projects/%s/undo", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodPost, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// Redo re-applies the most recently undone revision in projectID.
func (c *Client) Redo(ctx context.Context, projectID string) (*CommandResult, error) {
	var out CommandResult
	path := fmt.Sprintf("/api/v1/projects/%s/redo", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodPost, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePresence broadcasts the caller's active mode and selected component to projectID.
func (c *Client) UpdatePresence(ctx context.Context, projectID string, p Presence) (*Presence, error) {
	var out Presence
	path := fmt.Sprintf("/api/v1/projects/%s/presence", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodPost, path, p, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPresence returns the current active presences in projectID.
func (c *Client) GetPresence(ctx context.Context, projectID string) (map[string]Presence, error) {
	var resp struct {
		Presence map[string]Presence `json:"presence"`
	}
	path := fmt.Sprintf("/api/v1/projects/%s/presence", url.PathEscape(projectID))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp, true); err != nil {
		return nil, err
	}
	return resp.Presence, nil
}

// Compute executes any server-side physics domain against projectID's current snapshot.
func (c *Client) Compute(ctx context.Context, projectID string, domain ComputeDomain, params map[string]any) (*ComputeResult, error) {
	var out ComputeResult
	path := fmt.Sprintf("/api/v1/projects/%s/compute/%s", url.PathEscape(projectID), url.PathEscape(string(domain)))
	if err := c.doJSON(ctx, http.MethodPost, path, ComputeRequest{Params: params}, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// ComputeAero executes server-side 3D VLM + L0 drag buildup aerodynamics.
func (c *Client) ComputeAero(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeAero, params)
}

// ComputeProp executes server-side Brayton propulsion cycle analysis.
func (c *Client) ComputeProp(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeProp, params)
}

// ComputeStructures executes server-side V-n envelope and wingbox sizing analysis.
func (c *Client) ComputeStructures(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeStructures, params)
}

// ComputeFlight executes server-side nonlinear 6-DOF trim analysis.
func (c *Client) ComputeFlight(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeFlight, params)
}

// ComputeRadar executes server-side PO+SBR RCS, stealth audit, and IR signature analysis.
func (c *Client) ComputeRadar(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeRadar, params)
}

// ComputeTDP executes server-side coupled MIL-DTL-31000B TDP & 24-rule DFM evaluation.
func (c *Client) ComputeTDP(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeBlueprint, params)
}

// ComputeEvo executes server-side NSGA-II + neural-surrogate generative part evolution.
func (c *Client) ComputeEvo(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeEvo, params)
}

// ComputeComp executes server-side competitor-parity sizing or hypersonic thermal soak analysis.
func (c *Client) ComputeComp(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Compute(ctx, projectID, ComputeComp, params)
}

// CreateEncryptedVault seals proj client-side with password and uploads the opaque blob.
func (c *Client) CreateEncryptedVault(
	ctx context.Context,
	proj *storage.ProjectBundle,
	password string,
) (*BlindVaultSummary, error) {
	blob, err := storage.SealProjectBundle(proj, password)
	if err != nil {
		return nil, err
	}
	return c.createBlindVault(ctx, blob)
}

// CreateEncryptedVaultWithSecret seals proj client-side with a guarded SecretBuf and uploads the opaque blob.
func (c *Client) CreateEncryptedVaultWithSecret(
	ctx context.Context,
	proj *storage.ProjectBundle,
	secret *storage.SecretBuf,
) (*BlindVaultSummary, error) {
	blob, err := storage.SealProjectBundleWithSecret(proj, secret)
	if err != nil {
		return nil, err
	}
	return c.createBlindVault(ctx, blob)
}

func (c *Client) createBlindVault(ctx context.Context, blob []byte) (*BlindVaultSummary, error) {
	var out BlindVaultSummary
	err := c.doJSON(
		ctx,
		http.MethodPost,
		"/api/v1/vaults",
		CreateBlindVaultRequest{Ciphertext: blob},
		&out,
		true,
	)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateEncryptedVault seals proj client-side with password and replaces vaultID using OCC.
func (c *Client) UpdateEncryptedVault(
	ctx context.Context,
	vaultID string,
	expectedRev int64,
	proj *storage.ProjectBundle,
	password string,
) (*BlindVaultSummary, error) {
	blob, err := storage.SealProjectBundle(proj, password)
	if err != nil {
		return nil, err
	}
	return c.updateBlindVault(ctx, vaultID, expectedRev, blob)
}

// UpdateEncryptedVaultWithSecret seals proj client-side with secret and replaces vaultID using OCC.
func (c *Client) UpdateEncryptedVaultWithSecret(
	ctx context.Context,
	vaultID string,
	expectedRev int64,
	proj *storage.ProjectBundle,
	secret *storage.SecretBuf,
) (*BlindVaultSummary, error) {
	blob, err := storage.SealProjectBundleWithSecret(proj, secret)
	if err != nil {
		return nil, err
	}
	return c.updateBlindVault(ctx, vaultID, expectedRev, blob)
}

func (c *Client) updateBlindVault(
	ctx context.Context,
	vaultID string,
	expectedRev int64,
	blob []byte,
) (*BlindVaultSummary, error) {
	var out BlindVaultSummary
	path := fmt.Sprintf("/api/v1/vaults/%s", url.PathEscape(vaultID))
	req := UpdateBlindVaultRequest{
		ExpectedRevision: expectedRev,
		Ciphertext:       blob,
	}
	if err := c.doJSON(ctx, http.MethodPut, path, req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// LoadEncryptedVault downloads vaultID and decrypts it strictly client-side with password.
func (c *Client) LoadEncryptedVault(
	ctx context.Context,
	vaultID string,
	password string,
) (*storage.ProjectBundle, int64, error) {
	rec, err := c.getBlindVault(ctx, vaultID)
	if err != nil {
		return nil, 0, err
	}
	bundle, err := storage.OpenProjectBundle(rec.Ciphertext, password)
	if err != nil {
		return nil, 0, err
	}
	return bundle, rec.Revision, nil
}

// LoadEncryptedVaultWithSecret downloads vaultID and decrypts it strictly client-side with secret.
func (c *Client) LoadEncryptedVaultWithSecret(
	ctx context.Context,
	vaultID string,
	secret *storage.SecretBuf,
) (*storage.ProjectBundle, int64, error) {
	rec, err := c.getBlindVault(ctx, vaultID)
	if err != nil {
		return nil, 0, err
	}
	bundle, err := storage.OpenProjectBundleWithSecret(rec.Ciphertext, secret)
	if err != nil {
		return nil, 0, err
	}
	return bundle, rec.Revision, nil
}

func (c *Client) getBlindVault(ctx context.Context, vaultID string) (*BlindVaultRecord, error) {
	var out BlindVaultRecord
	path := fmt.Sprintf("/api/v1/vaults/%s", url.PathEscape(vaultID))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListEncryptedVaults lists opaque blind vault summaries hosted on the server.
func (c *Client) ListEncryptedVaults(ctx context.Context) ([]BlindVaultSummary, error) {
	var resp struct {
		Vaults []BlindVaultSummary `json:"vaults"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/vaults", nil, &resp, true); err != nil {
		return nil, err
	}
	if resp.Vaults == nil {
		return []BlindVaultSummary{}, nil
	}
	return resp.Vaults, nil
}

// DeleteEncryptedVault removes vaultID from the server.
func (c *Client) DeleteEncryptedVault(ctx context.Context, vaultID string) error {
	path := fmt.Sprintf("/api/v1/vaults/%s", url.PathEscape(vaultID))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, true)
}

// SubscribeEvents connects to GET /api/v1/projects/{id}/events and streams live SSE
// events into handler until ctx is cancelled or the server closes the connection.
// An optional readyCh (if non-nil in SubscribeEventsReady) is not needed here;
// SubscribeEvents blocks while streaming and returns nil on clean context cancellation.
func (c *Client) SubscribeEvents(ctx context.Context, projectID string, handler func(SSEEvent)) error {
	return c.subscribeEvents(ctx, projectID, handler, nil)
}

// SubscribeEventsReady behaves like SubscribeEvents but closes readyCh immediately
// once the HTTP SSE stream headers are established and the server has subscribed the client.
func (c *Client) SubscribeEventsReady(ctx context.Context, projectID string, readyCh chan<- struct{}, handler func(SSEEvent)) error {
	return c.subscribeEvents(ctx, projectID, handler, readyCh)
}

func (c *Client) subscribeEvents(ctx context.Context, projectID string, handler func(SSEEvent), readyCh chan<- struct{}) error {
	endpoint := fmt.Sprintf("%s/api/v1/projects/%s/events", c.baseURL, url.PathEscape(projectID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if tok := c.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := c.streamClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return parseErrorResponse(resp)
	}

	if readyCh != nil {
		close(readyCh)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var dataLines []string
	flushEvent := func() {
		if len(dataLines) == 0 {
			return
		}
		joined := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		var ev SSEEvent
		if err := json.Unmarshal([]byte(joined), &ev); err == nil && handler != nil {
			handler(ev)
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flushEvent()
			continue
		}
		if strings.HasPrefix(line, ":") {
			// SSE comment / keepalive
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flushEvent()

	if ctx.Err() != nil {
		return nil
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any, requireAuth bool) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if requireAuth {
		if tok := c.Token(); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseErrorResponse(resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxVaultBodyBytes)).Decode(out)
}

func parseErrorResponse(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusConflict {
		var ce ConflictError
		if err := json.Unmarshal(raw, &ce); err == nil && ce.CurrentRevision != "" {
			return &ce
		}
	}
	var ae APIError
	if err := json.Unmarshal(raw, &ae); err == nil && ae.Message != "" {
		if ae.Status == 0 {
			ae.Status = resp.StatusCode
		}
		return &ae
	}
	return &APIError{
		Code:    http.StatusText(resp.StatusCode),
		Message: strings.TrimSpace(string(raw)),
		Status:  resp.StatusCode,
	}
}
