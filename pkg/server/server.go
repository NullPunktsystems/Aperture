package server

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

// UserSeed defines a pre-configured user account for enterprise or dev mode.
type UserSeed struct {
	Username    string
	Password    string
	DisplayName string
	Role        Role
	ColorHex    string
}

// Config configures a Server instance for either Integrated Singleplayer or Enterprise Hosted mode.
type Config struct {
	ListenAddr         string        // e.g. "127.0.0.1:0" or ":8443"
	DataDir            string        // Optional persistent directory for .aperture projects
	Users              []UserSeed    // Pre-seeded user accounts
	SeedRefs           bool          // Seed built-in reference aircraft (c172, b747, f16, hale, 5thgen)
	Integrated         bool          // Singleplayer integrated localhost server mode
	SessionTTL         time.Duration // Defaults to 24h
	MaxVaultsPerUser     int           // Optional per-user blind vault count cap (defaults to 64)
	MaxTotalVaultBytes   int64         // Optional global blind vault byte cap (defaults to 512 MiB)
	MaxCommitsPerVault   int           // Optional per-vault commit count cap (defaults to 256)
	MaxCommitsPerProject int           // Optional per-project VCS commit count cap (defaults to 1000)
	MaxProjectVCSBytes   int64         // Optional per-project VCS snapshot byte cap (defaults to 128 MiB)
}

type storedUser struct {
	User     User
	SaltHex  string
	PassHash []byte
}

type sseSubscriber struct {
	id   uint64
	user User
	ch   chan SSEEvent
}

type projectRoom struct {
	mu          sync.RWMutex
	id          string
	store       *model.Store
	vcs         *projectVCS
	updatedAt   time.Time
	revisionSeq int64
	presence    map[string]Presence

	subMu       sync.Mutex
	subscribers map[uint64]*sseSubscriber
	nextSubID   uint64
	nextEventID atomic.Int64
}

func newProjectRoom(id string, initial *model.AircraftModel) (*projectRoom, error) {
	return newProjectRoomWithAuthor(id, initial, "system")
}

func newProjectRoomWithAuthor(id string, initial *model.AircraftModel, author string) (*projectRoom, error) {
	st, err := model.NewStore(initial)
	if err != nil {
		return nil, err
	}
	vcs, err := newProjectVCS(st.Snapshot(), author)
	if err != nil {
		return nil, err
	}
	return &projectRoom{
		id:          id,
		store:       st,
		vcs:         vcs,
		updatedAt:   time.Now().UTC(),
		revisionSeq: 1,
		presence:    make(map[string]Presence),
		subscribers: make(map[uint64]*sseSubscriber),
	}, nil
}

func (r *projectRoom) addSubscriber(u User) *sseSubscriber {
	r.subMu.Lock()
	defer r.subMu.Unlock()
	r.nextSubID++
	sub := &sseSubscriber{
		id:   r.nextSubID,
		user: u,
		ch:   make(chan SSEEvent, 64),
	}
	r.subscribers[sub.id] = sub
	return sub
}

func (r *projectRoom) removeSubscriber(id uint64) {
	r.subMu.Lock()
	defer r.subMu.Unlock()
	delete(r.subscribers, id)
}

func (r *projectRoom) activeSubscriberCount() int {
	r.subMu.Lock()
	defer r.subMu.Unlock()
	return len(r.subscribers)
}

func (r *projectRoom) broadcast(evType EventType, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := SSEEvent{
		ID:        r.nextEventID.Add(1),
		Type:      evType,
		ProjectID: r.id,
		Timestamp: time.Now().UTC(),
		Data:      raw,
	}
	r.subMu.Lock()
	defer r.subMu.Unlock()
	for _, sub := range r.subscribers {
		select {
		case sub.ch <- ev:
		default:
			// Drop oldest event if subscriber buffer is full so a slow client never stalls the hub.
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- ev:
			default:
			}
		}
	}
}

// Server is Aperture's authoritative HTTP + SSE engineering backend.
type Server struct {
	cfg       Config
	startedAt time.Time

	authMu   sync.RWMutex
	users    map[string]*storedUser
	sessions map[string]*Session

	roomsMu sync.RWMutex
	rooms   map[string]*projectRoom

	vaultsMu sync.RWMutex
	vaults   map[string]*BlindVaultRecord

	integratedToken string
	integratedUser  User

	mux        *http.ServeMux
	httpServer *http.Server
	listener   net.Listener
	addr       string

	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc
	closedCh       chan struct{}
	closeOnce      sync.Once
	wg             sync.WaitGroup
	jobCounter     atomic.Int64
	computeSem     chan struct{}
}

var defaultUserPalette = []string{
	"#38BDF8", "#34D399", "#FBBF24", "#F472B6", "#A78BFA", "#FB7185", "#2DD4BF", "#F97316",
}

// New constructs a configured Aperture Server without binding a network socket yet.
// Call Start(ctx) or ListenAndServe() to begin accepting connections.
func New(cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:0"
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 24 * time.Hour
	}

	sctx, scancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:            cfg,
		startedAt:      time.Now().UTC(),
		users:          make(map[string]*storedUser),
		sessions:       make(map[string]*Session),
		rooms:          make(map[string]*projectRoom),
		vaults:         make(map[string]*BlindVaultRecord),
		mux:            http.NewServeMux(),
		shutdownCtx:    sctx,
		shutdownCancel: scancel,
		closedCh:       make(chan struct{}),
		computeSem:     make(chan struct{}, 4),
	}

	// Register configured user accounts.
	for i, u := range cfg.Users {
		if err := s.registerUser(u, i); err != nil {
			scancel()
			return nil, err
		}
	}

	// Auto-provision local engineer identity + session token in integrated singleplayer mode.
	if cfg.Integrated {
		localUser := User{
			ID:          "usr_local",
			Username:    "local",
			DisplayName: "Local Engineer",
			Role:        RoleEngineer,
			ColorHex:    defaultUserPalette[0],
		}
		tok, err := randomHexToken("as_tok_", 32)
		if err != nil {
			scancel()
			return nil, err
		}
		now := time.Now().UTC()
		s.integratedUser = localUser
		s.integratedToken = tok
		s.sessions[tok] = &Session{
			Token:     tok,
			User:      localUser,
			CreatedAt: now,
			ExpiresAt: now.Add(365 * 24 * time.Hour),
		}
	}

	// Load existing persisted projects from DataDir if configured.
	if cfg.DataDir != "" {
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			scancel()
			return nil, fmt.Errorf("server: create data dir: %w", err)
		}
		if err := s.loadPersistedProjects(); err != nil {
			scancel()
			return nil, err
		}
		if err := s.loadPersistedVaults(); err != nil {
			scancel()
			return nil, err
		}
	}

	// Seed built-in reference aircraft if requested.
	if cfg.SeedRefs {
		if err := s.seedReferenceAircraft(); err != nil {
			scancel()
			return nil, err
		}
	}

	s.registerRoutes()
	s.httpServer = &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// StartIntegrated launches an ephemeral localhost singleplayer server on 127.0.0.1:0,
// auto-provisions a local engineer session token, seeds all 5 built-in reference aircraft,
// and returns immediately once the TCP listener is accepting connections.
func StartIntegrated(ctx context.Context) (*Server, error) {
	s, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		Integrated: true,
		SeedRefs:   true,
	})
	if err != nil {
		return nil, err
	}
	if err := s.Start(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// Start binds the configured TCP listener synchronously and serves HTTP/SSE in the background.
// Call Close() to shut down cleanly.
func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("server: listen %s: %w", s.cfg.ListenAddr, err)
	}
	s.listener = ln
	s.addr = ln.Addr().String()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_ = s.httpServer.Serve(ln)
	}()

	if ctx != nil && ctx.Done() != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			select {
			case <-ctx.Done():
				_ = s.Close()
			case <-s.closedCh:
			}
		}()
	}
	return nil
}

// ListenAndServeTLS starts the server with optional TLS certificates (if both cert and key are provided).
func (s *Server) ListenAndServeTLS(certFile, keyFile string) error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("server: listen %s: %w", s.cfg.ListenAddr, err)
	}
	s.listener = ln
	s.addr = ln.Addr().String()
	if certFile != "" && keyFile != "" {
		err = s.httpServer.ServeTLS(ln, certFile, keyFile)
	} else {
		err = s.httpServer.Serve(ln)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close gracefully terminates all active SSE streams, shuts down the HTTP server,
// and waits for all server goroutines to exit.
func (s *Server) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.shutdownCancel()
		close(s.closedCh)
		if s.httpServer != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := s.httpServer.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				closeErr = err
			}
		}
		s.wg.Wait()
	})
	return closeErr
}

// Addr returns the bound host:port address once started.
func (s *Server) Addr() string {
	return s.addr
}

// URL returns the base HTTP URL (e.g. "http://127.0.0.1:43210") once started.
func (s *Server) URL() string {
	if s.addr == "" {
		return ""
	}
	return "http://" + s.addr
}

// Handler returns the server's HTTP handler (useful for httptest or custom embedding).
func (s *Server) Handler() http.Handler {
	return s.mux
}

// IntegratedToken returns the auto-provisioned engineer bearer token in integrated mode.
func (s *Server) IntegratedToken() string {
	return s.integratedToken
}

// NewIntegratedClient returns a pre-authenticated *Client targeting this integrated server.
func (s *Server) NewIntegratedClient() *Client {
	c := NewClient(s.URL())
	c.SetToken(s.integratedToken)
	return c
}

func (s *Server) registerUser(seed UserSeed, idx int) error {
	uname := strings.TrimSpace(seed.Username)
	if uname == "" {
		return errors.New("server: user seed missing username")
	}
	role := seed.Role
	if role == "" {
		role = RoleEngineer
	}
	if !role.IsValid() {
		return fmt.Errorf("server: invalid role %q for user %q", role, uname)
	}
	display := seed.DisplayName
	if display == "" {
		display = uname
	}
	color := seed.ColorHex
	if color == "" {
		color = defaultUserPalette[idx%len(defaultUserPalette)]
	}
	saltBytes := make([]byte, 16)
	if _, err := rand.Read(saltBytes); err != nil {
		return err
	}
	saltHex := hex.EncodeToString(saltBytes)
	hash := hashPassword(saltHex, seed.Password)

	s.authMu.Lock()
	defer s.authMu.Unlock()
	s.users[uname] = &storedUser{
		User: User{
			ID:          "usr_" + uname,
			Username:    uname,
			DisplayName: display,
			Role:        role,
			ColorHex:    color,
		},
		SaltHex:  saltHex,
		PassHash: hash,
	}
	return nil
}

const (
	pbkdf2Iterations = 100_000
	pbkdf2KeyLen     = 32
	computeTimeout   = 120 * time.Second
)

func hashPassword(saltHex, password string) []byte {
	key, err := pbkdf2.Key(sha256.New, password, []byte(saltHex), pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		// Fallback should never trigger for valid SHA-256 + 32-byte key parameters.
		sum := sha256.Sum256([]byte(saltHex + ":" + password))
		return sum[:]
	}
	return key
}

func (s *Server) evictExpiredSessionsLocked(now time.Time) {
	for tok, sess := range s.sessions {
		if now.After(sess.ExpiresAt) {
			delete(s.sessions, tok)
		}
	}
}

func randomHexToken(prefix string, nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

func (s *Server) loadPersistedProjects() error {
	entries, err := os.ReadDir(s.cfg.DataDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".aperture") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".aperture")
		dir := filepath.Join(s.cfg.DataDir, entry.Name())
		_, ac, err := storage.LoadProject(dir)
		if err != nil {
			continue
		}
		room, err := newProjectRoom(id, ac)
		if err != nil {
			continue
		}
		s.rooms[id] = room
	}
	return nil
}

func (s *Server) persistRoomLocked(id string, m *model.AircraftModel) {
	if s.cfg.DataDir == "" || m == nil {
		return
	}
	dir := filepath.Join(s.cfg.DataDir, sanitizeProjectID(id)+".aperture")
	_ = storage.SaveProject(dir, storage.ProjectManifest{
		Schema:       model.SchemaProject,
		Name:         m.Meta.Name,
		AircraftFile: "aircraft.json",
	}, m)
}

func (s *Server) seedReferenceAircraft() error {
	for _, ref := range builtinRefTemplates {
		if _, exists := s.rooms[ref.ID]; exists {
			continue
		}
		ac, err := buildTemplateModel(ref.Template, ref.Name, "")
		if err != nil {
			return fmt.Errorf("server: seed %s: %w", ref.ID, err)
		}
		room, err := newProjectRoom(ref.ID, ac)
		if err != nil {
			return err
		}
		s.rooms[ref.ID] = room
		s.persistRoomLocked(ref.ID, ac)
	}
	return nil
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("GET /api/v1/auth/me", s.withAuth(s.handleMe))
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.withAuth(s.handleLogout))

	s.mux.HandleFunc("GET /api/v1/projects", s.withAuth(s.handleListProjects))
	s.mux.HandleFunc("POST /api/v1/projects", s.withAuth(s.handleCreateProject))
	s.mux.HandleFunc("GET /api/v1/projects/{id}", s.withAuth(s.handleGetProject))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/commands", s.withAuth(s.handleSubmitCommand))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/undo", s.withAuth(s.handleUndo))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/redo", s.withAuth(s.handleRedo))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/presence", s.withAuth(s.handleGetPresence))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/presence", s.withAuth(s.handleUpdatePresence))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/events", s.withAuthOptions(s.handleEvents, true))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/compute/{domain}", s.withAuth(s.handleCompute))

	s.mux.HandleFunc("GET /api/v1/projects/{id}/branches", s.withAuth(s.handleListBranches))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/branches", s.withAuth(s.handleCreateBranch))
	s.mux.HandleFunc("DELETE /api/v1/projects/{id}/branches/{branch...}", s.withAuth(s.handleDeleteBranch))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/commits", s.withAuth(s.handleListCommits))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/commits", s.withAuth(s.handleCreateCommit))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/commits/{commit_id}", s.withAuth(s.handleGetCommit))
	s.mux.HandleFunc("GET /api/v1/projects/{id}/diff", s.withAuth(s.handleDiffCommits))
	s.mux.HandleFunc("POST /api/v1/projects/{id}/merge", s.withAuth(s.handleMergeBranch))

	s.mux.HandleFunc("POST /api/v1/vaults", s.withAuth(s.handleCreateVault))
	s.mux.HandleFunc("GET /api/v1/vaults", s.withAuth(s.handleListVaults))
	s.mux.HandleFunc("GET /api/v1/vaults/{id}", s.withAuth(s.handleGetVault))
	s.mux.HandleFunc("PUT /api/v1/vaults/{id}", s.withAuth(s.handleUpdateVault))
	s.mux.HandleFunc("DELETE /api/v1/vaults/{id}", s.withAuth(s.handleDeleteVault))
	s.mux.HandleFunc("PUT /api/v1/vaults/{id}/collaborators", s.withAuth(s.handleSetVaultCollaborators))
	s.mux.HandleFunc("GET /api/v1/vaults/{id}/branches", s.withAuth(s.handleListVaultBranches))
	s.mux.HandleFunc("GET /api/v1/vaults/{id}/commits", s.withAuth(s.handleListVaultCommits))
	s.mux.HandleFunc("POST /api/v1/vaults/{id}/commits", s.withAuth(s.handlePushVaultCommit))
}

type authedHandler func(w http.ResponseWriter, r *http.Request, sess *Session)

func (s *Server) withAuth(next authedHandler) http.HandlerFunc {
	return s.withAuthOptions(next, false)
}

func (s *Server) withAuthOptions(next authedHandler, allowQueryToken bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearerToken(r, allowQueryToken)
		if tok == "" {
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		now := time.Now().UTC()
		s.authMu.RLock()
		sess, ok := s.sessions[tok]
		s.authMu.RUnlock()
		if !ok {
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session token")
			return
		}
		if now.After(sess.ExpiresAt) {
			s.authMu.Lock()
			delete(s.sessions, tok)
			s.evictExpiredSessionsLocked(now)
			s.authMu.Unlock()
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session token")
			return
		}
		next(w, r, sess)
	}
}

func extractBearerToken(r *http.Request, allowQuery bool) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if allowQuery {
		if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
			return q
		}
	}
	return ""
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	mode := "enterprise"
	if s.cfg.Integrated {
		mode = "integrated"
	}
	s.roomsMu.RLock()
	cnt := len(s.rooms)
	s.roomsMu.RUnlock()
	writeJSON(w, http.StatusOK, HealthResponse{
		Status:       "ok",
		Mode:         mode,
		Version:      ServerVersion,
		StartedAt:    s.startedAt,
		UptimeSec:    time.Since(s.startedAt).Seconds(),
		ProjectCount: cnt,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	s.authMu.RLock()
	su, ok := s.users[strings.TrimSpace(req.Username)]
	s.authMu.RUnlock()
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	gotHash := hashPassword(su.SaltHex, req.Password)
	if subtle.ConstantTimeCompare(gotHash, su.PassHash) != 1 {
		writeAPIError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}

	tok, err := randomHexToken("as_tok_", 32)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "failed to generate session token")
		return
	}
	now := time.Now().UTC()
	sess := &Session{
		Token:     tok,
		User:      su.User,
		CreatedAt: now,
		ExpiresAt: now.Add(s.cfg.SessionTTL),
	}
	s.authMu.Lock()
	s.evictExpiredSessionsLocked(now)
	s.sessions[tok] = sess
	s.authMu.Unlock()

	writeJSON(w, http.StatusOK, LoginResponse{
		Token:     sess.Token,
		User:      sess.User,
		ExpiresAt: sess.ExpiresAt,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, sess *Session) {
	writeJSON(w, http.StatusOK, sess.User)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.authMu.Lock()
	delete(s.sessions, sess.Token)
	s.authMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request, sess *Session) {
	s.roomsMu.RLock()
	list := make([]ProjectSummary, 0, len(s.rooms))
	for _, rm := range s.rooms {
		rm.mu.RLock()
		snap := rm.store.Snapshot()
		list = append(list, ProjectSummary{
			ID:             rm.id,
			Name:           snap.Meta.Name,
			Classification: snap.Meta.Classification,
			Revision:       snap.Revision,
			ActiveUsers:    rm.activeSubscriberCount(),
			UpdatedAt:      rm.updatedAt,
		})
		rm.mu.RUnlock()
	}
	s.roomsMu.RUnlock()

	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"projects": list})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot create projects", sess.User.Role))
		return
	}
	var req CreateProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	var ac *model.AircraftModel
	var err error
	if req.Model != nil {
		ac, err = req.Model.Clone()
		if err == nil {
			if req.Name != "" {
				ac.Meta.Name = req.Name
			}
			if req.Description != "" {
				ac.Meta.Description = req.Description
			}
			err = ac.Finalize()
		}
	} else {
		ac, err = buildTemplateModel(req.Template, req.Name, req.Description)
	}
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_model", err.Error())
		return
	}

	projID := sanitizeProjectID(req.ID)
	if projID == "" {
		projID = sanitizeProjectID(ac.Meta.Name)
	}
	if projID == "" {
		projID, _ = randomHexToken("proj_", 6)
	}

	room, err := newProjectRoomWithAuthor(projID, ac, sess.User.ID)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	s.roomsMu.Lock()
	if _, exists := s.rooms[projID]; exists {
		s.roomsMu.Unlock()
		writeAPIError(w, http.StatusConflict, "project_exists", fmt.Sprintf("project %q already exists", projID))
		return
	}
	s.rooms[projID] = room
	s.persistRoomLocked(projID, ac)
	s.roomsMu.Unlock()

	writeJSON(w, http.StatusCreated, roomSnapshot(room))
}

func (s *Server) getRoom(id string) (*projectRoom, bool) {
	s.roomsMu.RLock()
	defer s.roomsMu.RUnlock()
	rm, ok := s.rooms[id]
	return rm, ok
}

func roomSnapshot(rm *projectRoom) ProjectSnapshot {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	snap := rm.store.Snapshot()
	pres := make(map[string]Presence, len(rm.presence))
	for k, v := range rm.presence {
		pres[k] = v
	}
	return ProjectSnapshot{
		ID:          rm.id,
		Name:        snap.Meta.Name,
		Revision:    snap.Revision,
		Model:       snap,
		Presence:    pres,
		UpdatedAt:   rm.updatedAt,
		RevisionSeq: rm.revisionSeq,
	}
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, roomSnapshot(rm))
}

func (s *Server) handleSubmitCommand(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q is read-only and cannot submit commands", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var env CommandEnvelope
	if err := decodeJSON(r, &env); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// Always attribute commands to the authenticated session user.
	env.Author = sess.User.Username
	cmd, err := buildCommand(env)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_command", err.Error())
		return
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if env.BaseRevision != "" && env.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", env.BaseRevision, cur.Revision),
			ExpectedRevision: env.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	if env.BaseRevision == "" {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusBadRequest, "missing_base_revision", "base_revision is required for optimistic concurrency control")
		return
	}

	next, diff, err := rm.store.Commit(cmd)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusBadRequest, "command_failed", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: next.ParentRev,
		Op:             env.Op,
		Author:         env.Author,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: next.ParentRev,
		Op:             env.Op,
		Author:         env.Author,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot undo", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var occReq struct {
		BaseRevision model.RevisionID `json:"base_revision,omitempty"`
	}
	if r.Body != nil {
		if err := decodeJSONOptional(r, &occReq); err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if occReq.BaseRevision != "" && occReq.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", occReq.BaseRevision, cur.Revision),
			ExpectedRevision: occReq.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	prevRev := cur.Revision
	next, err := rm.store.Undo()
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "undo_unavailable", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	diff := model.DiffSummary{ChangedPaths: []string{"*"}, HumanSummary: "Undo"}
	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: prevRev,
		Op:             "undo",
		Author:         sess.User.Username,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: prevRev,
		Op:             "undo",
		Author:         sess.User.Username,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot redo", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var occReq struct {
		BaseRevision model.RevisionID `json:"base_revision,omitempty"`
	}
	if r.Body != nil {
		if err := decodeJSONOptional(r, &occReq); err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if occReq.BaseRevision != "" && occReq.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", occReq.BaseRevision, cur.Revision),
			ExpectedRevision: occReq.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	prevRev := cur.Revision
	next, err := rm.store.Redo()
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "redo_unavailable", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	diff := model.DiffSummary{ChangedPaths: []string{"*"}, HumanSummary: "Redo"}
	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: prevRev,
		Op:             "redo",
		Author:         sess.User.Username,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: prevRev,
		Op:             "redo",
		Author:         sess.User.Username,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleGetPresence(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	rm.mu.RLock()
	pres := make(map[string]Presence, len(rm.presence))
	for k, v := range rm.presence {
		pres[k] = v
	}
	rm.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"presence": pres})
}

func (s *Server) handleUpdatePresence(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	var req Presence
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	p := Presence{
		UserID:       sess.User.ID,
		DisplayName:  sess.User.DisplayName,
		ColorHex:     sess.User.ColorHex,
		ActiveMode:   req.ActiveMode,
		SelectedComp: req.SelectedComp,
		UpdatedAt:    time.Now().UTC(),
	}
	if req.ColorHex != "" {
		p.ColorHex = req.ColorHex
	}

	rm.mu.Lock()
	rm.presence[sess.User.ID] = p
	rm.mu.Unlock()

	rm.broadcast(EventPresenceUpdated, PresenceUpdatedEvent{Presence: p})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sub := rm.addSubscriber(sess.User)
	defer func() {
		rm.removeSubscriber(sub.id)
		rm.broadcast(EventUserLeft, UserPresenceEvent{
			UserID:      sess.User.ID,
			DisplayName: sess.User.DisplayName,
			Role:        sess.User.Role,
			ColorHex:    sess.User.ColorHex,
		})
	}()

	// Flush initial SSE comment so the client immediately receives headers and knows the stream is live.
	_, _ = fmt.Fprintf(w, ": connected project=%s user=%s\n\n", rm.id, sess.User.Username)
	flusher.Flush()

	rm.broadcast(EventUserJoined, UserPresenceEvent{
		UserID:      sess.User.ID,
		DisplayName: sess.User.DisplayName,
		Role:        sess.User.Role,
		ColorHex:    sess.User.ColorHex,
	})

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCtx.Done():
			return
		case <-keepalive.C:
			_, err := fmt.Fprint(w, ": keepalive\n\n")
			if err != nil {
				return
			}
			flusher.Flush()
		case ev := <-sub.ch:
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleCompute(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	domain := ComputeDomain(strings.ToLower(strings.TrimSpace(r.PathValue("domain"))))
	if !domain.IsValid() {
		writeAPIError(w, http.StatusBadRequest, "invalid_domain", fmt.Sprintf("unsupported compute domain %q", domain))
		return
	}

	var req ComputeRequest
	if r.Body != nil {
		err := decodeJSONOptional(r, &req)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	if domain == ComputeEvo && strings.EqualFold(paramString(req.Params, "backend", ""), "colab_gpu") {
		if !sess.User.Role.CanMutate() {
			writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q is not permitted to invoke colab_gpu compute", sess.User.Role))
			return
		}
	}

	// Enforce bounded concurrency across all compute jobs.
	select {
	case s.computeSem <- struct{}{}:
		defer func() { <-s.computeSem }()
	case <-r.Context().Done():
		writeAPIError(w, http.StatusServiceUnavailable, "compute_cancelled", "compute request cancelled while waiting for worker slot")
		return
	case <-s.shutdownCtx.Done():
		writeAPIError(w, http.StatusServiceUnavailable, "server_shutting_down", "server shutting down")
		return
	}

	computeCtx, computeCancel := context.WithTimeout(r.Context(), computeTimeout)
	defer computeCancel()

	// Snapshot under rm.mu.RLock so concurrent VCS main-branch sync cannot race on rm.store.
	rm.mu.RLock()
	snap := rm.store.Snapshot()
	rm.mu.RUnlock()
	jobID := fmt.Sprintf("job_%s_%d", domain, s.jobCounter.Add(1))
	start := time.Now()

	rm.broadcast(EventJobProgress, JobProgressEvent{
		JobID:      jobID,
		Domain:     domain,
		RevisionID: snap.Revision,
		Author:     sess.User.Username,
		Stage:      "running",
		Progress:   0.1,
	})

	data, err := executeCompute(computeCtx, domain, snap, req.Params)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		rm.broadcast(EventJobCompleted, JobCompletedEvent{
			JobID:      jobID,
			Domain:     domain,
			RevisionID: snap.Revision,
			Author:     sess.User.Username,
			Status:     "failed",
			ElapsedMS:  elapsed,
			Error:      err.Error(),
		})
		writeJSON(w, http.StatusUnprocessableEntity, ComputeResult{
			JobID:      jobID,
			ProjectID:  rm.id,
			RevisionID: snap.Revision,
			Domain:     domain,
			Status:     "failed",
			ElapsedMS:  elapsed,
			Error:      err.Error(),
		})
		return
	}

	rm.broadcast(EventJobCompleted, JobCompletedEvent{
		JobID:      jobID,
		Domain:     domain,
		RevisionID: snap.Revision,
		Author:     sess.User.Username,
		Status:     "completed",
		ElapsedMS:  elapsed,
	})

	writeJSON(w, http.StatusOK, ComputeResult{
		JobID:      jobID,
		ProjectID:  rm.id,
		RevisionID: snap.Revision,
		Domain:     domain,
		Status:     "completed",
		ElapsedMS:  elapsed,
		Data:       data,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 16<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}

func decodeJSONOptional(r *http.Request, dst any) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, APIError{
		Code:    code,
		Message: msg,
		Status:  status,
	})
}

func sanitizeProjectID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}
