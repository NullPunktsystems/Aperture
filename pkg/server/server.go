package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vault"
)

// Config configures an Aperture Server instance for either Integrated Singleplayer
// or Enterprise Hosted mode.
type Config struct {
	ListenAddr           string
	DataDir              string
	Users                []UserSeed
	SeedRefs             bool
	Integrated           bool
	LocalPeerMode        bool
	SessionTTL           time.Duration
	MaxVaultsPerUser     int
	MaxTotalVaultBytes   int64
	MaxCommitsPerVault   int
	MaxCommitsPerProject int
	MaxProjectVCSBytes   int64
	RequireLicense       bool
	LicenseStatus        *license.Status
	LicensePath          string
	LicenseVerifyOpts    license.VerifyOptions
	SeatTTL              time.Duration
}

// Server wraps Gongjang-core/pkg/server.Server with Aperture's typed client helper.
type Server struct {
	*coresrv.Server
}

// NewIntegratedClient returns a pre-authenticated *Client targeting this integrated server.
func (s *Server) NewIntegratedClient() *Client {
	c := s.Server.NewIntegratedClient()
	c.SetVaultFormat(apertureVaultFormat())
	return &Client{TypedClient: coresrv.NewTypedClient[model.AircraftModel, storage.ProjectBundle](c)}
}

// Client wraps Gongjang-core/pkg/server.TypedClient with Aperture's typed
// AircraftModel and ProjectBundle helpers.
type Client struct {
	*coresrv.TypedClient[model.AircraftModel, storage.ProjectBundle]
}

func apertureVaultFormat() vault.Format {
	f, err := vault.NewFormat(storage.VaultMagic, "aperture-vault-v1-aead", storage.VaultMinIterations)
	if err != nil {
		panic(err)
	}
	return f
}

// NewClient creates a new Aperture HTTP+SSE client pre-configured with Aperture's APTVLT01 vault format.
func NewClient(baseURL string) *Client {
	c := coresrv.NewClient(baseURL)
	c.SetVaultFormat(apertureVaultFormat())
	return &Client{TypedClient: coresrv.NewTypedClient[model.AircraftModel, storage.ProjectBundle](c)}
}

// ComputeAero triggers server-side aerodynamic compute on projectID.
func (c *Client) ComputeAero(ctx context.Context, projectID string, params map[string]any) (*ComputeResult, error) {
	return c.Client.Compute(ctx, projectID, ComputeAero, params)
}

type apertureDomainAdapter struct {
	coresrv.DefaultDomainAdapter
}

func (a apertureDomainAdapter) Canonicalize(raw json.RawMessage) (json.RawMessage, coresrv.ProjectMeta, error) {
	var ac model.AircraftModel
	if err := json.Unmarshal(raw, &ac); err == nil && (ac.Meta.Name != "" || len(ac.Geometry.Wings) > 0 || len(ac.Geometry.Fuselages) > 0) {
		_ = ac.Finalize()
		canon, err := json.Marshal(&ac)
		if err == nil {
			return canon, coresrv.ProjectMeta{
				Name:           ac.Meta.Name,
				Classification: ac.Meta.Classification,
				Description:    ac.Meta.Description,
			}, nil
		}
	}
	return a.DefaultDomainAdapter.Canonicalize(raw)
}

func (a apertureDomainAdapter) NewTemplate(template, name, description string) (json.RawMessage, error) {
	ac, err := buildTemplateModel(template, name, description)
	if err != nil {
		return nil, err
	}
	return json.Marshal(ac)
}

func (a apertureDomainAdapter) ApplyCommand(ctx context.Context, current json.RawMessage, env coresrv.CommandEnvelope) (json.RawMessage, coresrv.DiffSummary, error) {
	switch strings.ToLower(strings.TrimSpace(env.Op)) {
	case "replace", "patch":
		return a.DefaultDomainAdapter.ApplyCommand(ctx, current, env)
	}
	cmd, err := buildCommand(env)
	if err != nil {
		return nil, coresrv.DiffSummary{}, err
	}
	var ac model.AircraftModel
	if err := json.Unmarshal(current, &ac); err != nil {
		return nil, coresrv.DiffSummary{}, fmt.Errorf("server: decode aircraft model: %w", err)
	}
	st, err := model.NewStore(&ac)
	if err != nil {
		return nil, coresrv.DiffSummary{}, err
	}
	next, diff, err := st.Commit(cmd)
	if err != nil {
		return nil, coresrv.DiffSummary{}, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return nil, coresrv.DiffSummary{}, err
	}
	return raw, coresrv.DiffSummary{
		ChangedPaths: diff.ChangedPaths,
		HumanSummary: diff.HumanSummary,
	}, nil
}

// New constructs a configured Aperture Server backed by Gongjang-core/pkg/server
// with all 8 Aperture physics compute domains registered.
func New(cfg Config) (*Server, error) {
	vf := apertureVaultFormat()
	coreCfg := coresrv.Config{
		ListenAddr:           cfg.ListenAddr,
		DataDir:              cfg.DataDir,
		Users:                cfg.Users,
		Adapter:              apertureDomainAdapter{},
		VaultFormat:          &vf,
		Integrated:           cfg.Integrated,
		LocalPeerMode:        cfg.LocalPeerMode,
		SessionTTL:           cfg.SessionTTL,
		MaxVaultsPerUser:     cfg.MaxVaultsPerUser,
		MaxTotalVaultBytes:   cfg.MaxTotalVaultBytes,
		MaxCommitsPerVault:   cfg.MaxCommitsPerVault,
		MaxCommitsPerProject: cfg.MaxCommitsPerProject,
		MaxProjectVCSBytes:   cfg.MaxProjectVCSBytes,
		RequireLicense:       cfg.RequireLicense,
		LicenseStatus:        cfg.LicenseStatus,
		LicensePath:          cfg.LicensePath,
		LicenseVerifyOpts:    cfg.LicenseVerifyOpts,
		SeatTTL:              cfg.SeatTTL,
	}
	if cfg.SeedRefs {
		for _, ref := range builtinRefTemplates {
			coreCfg.InitialProjects = append(coreCfg.InitialProjects, coresrv.ProjectSeed{
				ID:       ref.ID,
				Name:     ref.Name,
				Template: ref.Template,
			})
		}
	}

	srv, err := coresrv.New(coreCfg)
	if err != nil {
		return nil, err
	}

	domains := []ComputeDomain{
		ComputeAero, ComputeProp, ComputeStructures, ComputeFlight,
		ComputeRadar, ComputeBlueprint, ComputeEvo, ComputeComp,
	}
	for _, dom := range domains {
		d := dom
		if err := srv.RegisterCompute(d, coresrv.ComputeRunnerFunc(func(ctx context.Context, job coresrv.ComputeJobContext) (map[string]any, error) {
			var ac model.AircraftModel
			if err := json.Unmarshal(job.Document, &ac); err != nil {
				return nil, fmt.Errorf("server: decode aircraft model: %w", err)
			}
			_ = ac.Finalize()
			return executeCompute(ctx, d, &ac, job.Params)
		})); err != nil {
			_ = srv.Close()
			return nil, err
		}
	}
	return &Server{Server: srv}, nil
}

// StartIntegrated launches an ephemeral singleplayer localhost Aperture server on 127.0.0.1:0.
func StartIntegrated(ctx context.Context) (*Server, error) {
	srv, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		Integrated: true,
		SeedRefs:   true,
	})
	if err != nil {
		return nil, err
	}
	if err := srv.Start(ctx); err != nil {
		_ = srv.Close()
		return nil, err
	}
	return srv, nil
}

// StartLocalPeer launches a loopback/LAN/SSH-tunnel local-peer collaboration
// server (Pro up to 3 concurrent peers; Enterprise-only endpoints disabled).
func StartLocalPeer(ctx context.Context, opts ...func(*Config)) (*Server, error) {
	cfg := Config{
		ListenAddr:     "127.0.0.1:0",
		LocalPeerMode:  true,
		RequireLicense: true,
		SeedRefs:       true,
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&cfg)
		}
	}
	cfg.LocalPeerMode = true
	srv, err := New(cfg)
	if err != nil {
		return nil, err
	}
	if err := srv.Start(ctx); err != nil {
		_ = srv.Close()
		return nil, err
	}
	return srv, nil
}
