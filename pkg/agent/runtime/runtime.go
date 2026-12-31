package runtime

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	dagger "dagger.io/dagger/core"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"gorm.io/gorm"

	"github.com/verdverm/veg/pkg/agent/agents"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/api"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/yagu"
)

// Params holds plain configuration values and core-owned shared service
// handles for constructing an agent Runtime without hidden side effects.
type Params struct {
	Ctx         context.Context
	AppName     string
	DB          *gorm.DB
	Config      *agentconfig.Config
	Dagger      *dagger.Query
	Environ     *environ.Service
	SessionSvc  session.Service
	PromptQueue vegsession.PromptQueue
}

type Runtime struct {
	AppName string

	Ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	db     *gorm.DB
	e      *echo.Echo

	// services
	S           session.Service
	PromptQueue vegsession.PromptQueue
	environ     *environ.Service

	// agentic stuff
	Models  map[string]model.LLM
	Agentic *agentconfig.Config

	// rich per-model metadata fetched from the configured upstreams'
	// /v1/models, keyed by upstream base URL then model ID.
	ModelInfos    map[string]map[string]*models.ModelInfo
	modelInfoOnce sync.Once
	tokenizerOnce sync.Once
	tokenizerErr  error

	// clients & comms
	ApiRuntime *api.Runtime
	Handlers   map[string]Handler
	clients    map[*Client]bool
	register   chan *Client
	unregister chan *Client

	sessions   map[string]*common.Session
	sessionsMx sync.RWMutex

	promptSubs   map[string]map[*PromptSubscription]struct{}
	promptSubsMx sync.Mutex
}

type Handler func(*Runtime, *Client, *Message)

// NewRuntime constructs AR from explicit Params. It wires the session service
// and environment over the supplied handles, and performs no Dagger dialing,
// server/WS route mounting, prompt recovery, or queue resumption.
func NewRuntime(p Params) (*Runtime, error) {
	parent := p.Ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	appName := p.AppName
	if appName == "" {
		appName = "veg"
	}
	cfg := p.Config
	if cfg == nil {
		cfg = agentconfig.NewConfig()
	}
	R := &Runtime{
		AppName:     appName,
		Ctx:         ctx,
		cancel:      cancel,
		db:          p.DB,
		Agentic:     cfg,
		Models:      make(map[string]model.LLM),
		Handlers:    make(map[string]Handler),
		clients:     make(map[*Client]bool),
		register:    make(chan *Client),
		unregister:  make(chan *Client),
		sessions:    make(map[string]*common.Session),
		promptSubs:  make(map[string]map[*PromptSubscription]struct{}),
		S:           p.SessionSvc,
		PromptQueue: p.PromptQueue,
	}

	if R.S == nil {
		if R.db == nil {
			cancel()
			return nil, fmt.Errorf("agent runtime requires Params.DB or Params.SessionSvc")
		}
		s, err := vegsession.NewSessionServiceGorm(R.db)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("while initializing Runtime.SessionService: %w", err)
		}
		R.S = s
	}
	if R.PromptQueue == nil {
		if pq, ok := R.S.(vegsession.PromptQueue); ok {
			R.PromptQueue = pq
		} else {
			cancel()
			return nil, fmt.Errorf("session service does not implement prompt queue")
		}
	}
	if p.SessionSvc == nil {
		if err := vegsession.AutoMigrate(R.S); err != nil {
			cancel()
			return nil, fmt.Errorf("while migrating Runtime.SessionService: %w", err)
		}
	}

	switch {
	case p.Environ != nil:
		R.environ = p.Environ
	case p.Dagger != nil && R.db != nil:
		le, err := environ.New(ctx, R.db, p.Dagger)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("while initializing Runtime.EnvironService: %w", err)
		}
		R.environ = le
		environ.SetDefault(le)
	}

	return R, nil
}

// Close cancels AR.Ctx and its background work. It is safe to call repeatedly.
func (r *Runtime) Close() error {
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}

func (r *Runtime) GetAppName() string {
	return r.AppName
}

func (r *Runtime) GetSessionService() session.Service {
	return r.S
}

func (r *Runtime) GetPromptQueue() vegsession.PromptQueue {
	return r.PromptQueue
}

func (r *Runtime) GetAgenticConfig() *agentconfig.Config {
	return r.Agentic
}

func (r *Runtime) GetModels() map[string]model.LLM {
	return r.Models
}

// GetModelInfos returns the rich per-model metadata fetched at startup,
// keyed by upstream base URL then model ID. May be empty or still filling
// in while the startup fetch is in flight.
func (r *Runtime) GetModelInfos() map[string]map[string]*models.ModelInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ModelInfos
}

// SetupModels builds LLM clients from r.Agentic.Models (already keyed with
// metadata name fallback during decode) using the resolved model config.
func (R *Runtime) SetupModels() error {
	for name, m := range R.Agentic.Models {
		m = agents.ResolveModel(R.Agentic.Defaults, R.Agentic.Providers, m)
		switch m.Provider {
		case "openai", "":
			headers := models.NewHeaderConfig(m)
			llm, err := models.OpenAI(R.Ctx, m.Id, m.BaseURL, headers)
			if err != nil {
				return fmt.Errorf("while init'n model %q: %w", name, err)
			}
			R.Models[name] = llm
		default:
			return fmt.Errorf("while init'n model %q, unknown provider: %q", name, m.Provider)
		}
	}
	return nil
}

// SetupTokenizer configures the process-global tokenizer once per Runtime.
func (R *Runtime) SetupTokenizer() error {
	R.tokenizerOnce.Do(func() {
		resolved := make(map[string]agentconfig.Model, len(R.Agentic.Models))
		for name, m := range R.Agentic.Models {
			resolved[name] = agents.ResolveModel(R.Agentic.Defaults, R.Agentic.Providers, m)
		}
		R.tokenizerErr = policy.ConfigureTokenizer(R.Agentic.Tokenizer, resolved)
	})
	return R.tokenizerErr
}

// StartModelInfoFetch starts the background /v1/models fetch once per Runtime.
func (R *Runtime) StartModelInfoFetch() {
	R.modelInfoOnce.Do(func() {
		var upstreams []models.Upstream
		seen := make(map[string]bool)
		for _, m := range R.Agentic.Models {
			m = agents.ResolveModel(R.Agentic.Defaults, R.Agentic.Providers, m)
			u := strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			upstreams = append(upstreams, models.Upstream{BaseURL: u, Headers: models.NewHeaderConfig(m)})
		}
		if len(upstreams) == 0 {
			return
		}
		go func() {
			infos := models.FetchModelInfos(R.Ctx, upstreams)
			R.mu.Lock()
			R.ModelInfos = infos
			R.mu.Unlock()
		}()
	})
}

func (r *Runtime) SessionService() session.Service {
	return r.S
}

func (r *Runtime) handleMessage(c *Client, m *Message) {
	h, ok := r.Handlers[m.Type]
	if ok {
		h(r, c, m)
	}
}

// ReadEnvConfig loads legacy agentic CUE config into r.Agentic.
func (R *Runtime) ReadEnvConfig() error {
	gdir, err := yagu.FindGitRepoAbsPath(".")
	if err != nil {
		return fmt.Errorf("while searching for git root: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("while getting cwd: %w", err)
	}

	bdir := gdir
	if gdir == "" {
		bdir = cwd
	}

	rdir, err := filepath.Rel(cwd, bdir)
	if err != nil {
		return fmt.Errorf("while relativing dir: %w", err)
	}

	adir := filepath.Join(rdir, consts.VEG_REPO_LOCAL_PATH)
	if strings.HasPrefix(adir, ".veg/") {
		adir = "./" + adir
	}

	R.Agentic, err = agents.OldAgenticCUE(adir, R.Models)
	if err != nil {
		err = cuetils.ExpandCueError(err)
		return fmt.Errorf("while loading AgenticCUE:\n%s", err)
	}

	return nil
}

// MountRoutes attaches REST routes onto a caller-supplied Echo instance.
// Server composition owns calling this; NewRuntime never does.
func (r *Runtime) MountRoutes(e *echo.Echo) error {
	e.Use(middleware.Recover())
	apiRuntime, err := api.Setup(r.AppName, e, r.S, r.Agentic)
	if err != nil {
		return err
	}
	r.ApiRuntime = apiRuntime
	r.e = e
	return nil
}

// initServer is retained only for opt-in server setup on an owned Echo.
func (r *Runtime) initServer() error {
	e := echo.New()
	e.HideBanner = true
	e.GET("/", r.serveWs)
	e.GET("/alive", func(c echo.Context) error {
		return c.String(http.StatusOK, "Hello, World!")
	})
	return r.MountRoutes(e)
}
