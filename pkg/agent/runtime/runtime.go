package runtime

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"gorm.io/gorm"

	"github.com/verdverm/veg/pkg/agent"
	"github.com/verdverm/veg/pkg/agent/agents"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/api"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/agent/tools/limits"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/env"
	vegruntime "github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/templates"
	"github.com/verdverm/veg/pkg/yagu"
)

// TODO, make these env vars

type Runtime struct {
	AppName string

	Ctx context.Context
	mu  sync.Mutex // To protect clients map among other things
	db  *gorm.DB
	e   *echo.Echo

	// services
	S           session.Service
	PromptQueue vegsession.PromptQueue

	// agentic stuff
	Models  map[string]model.LLM
	Agentic *agentconfig.Config

	// rich per-model metadata fetched from the configured upstreams'
	// /v1/models, keyed by upstream base URL then model ID. Fetched once
	// at startup in the background; failures leave entries missing and the
	// TUI falls back to placeholder display.
	ModelInfos map[string]map[string]*models.ModelInfo

	// veg runtime
	VegRuntime *vegruntime.Runtime

	// Copying(read-only) in temporarily(?) until more of the things here get lifted
	// it at least lets us start refactoring code here around the top-level runtime and CUE fabric
	Envs     []*env.Env
	Agentics []*agent.Agentic

	// clients & comms
	// TODO, this is stuff we should move up and support multiple subsystems with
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

func NewRuntime(
	hr *vegruntime.Runtime,
) (*Runtime, error) {
	ctx := context.Background()

	R := &Runtime{
		AppName:    "veg",
		Ctx:        ctx,
		db:         hr.DB,
		Envs:       hr.Envs,
		Agentics:   hr.Agentics,
		VegRuntime: hr,
		Models:     make(map[string]model.LLM),
		Handlers:   make(map[string]Handler),
		clients:    make(map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		sessions:   make(map[string]*common.Session),
		promptSubs: make(map[string]map[*PromptSubscription]struct{}),
	}

	// init components
	err := R.init()
	if err != nil {
		return R, err
	}
	if err := R.RecoverPrompts(ctx); err != nil {
		return R, fmt.Errorf("recover prompt queue: %w", err)
	}

	return R, nil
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

// fetchModelInfos fetches /v1/models for each distinct configured upstream
// base URL, once, in the background. Models are resolved through the same
// defaults/providers merge as initModels so the fetch sends the provider's
// auth headers. Never fatal.
func (r *Runtime) fetchModelInfos() {
	var upstreams []models.Upstream
	seen := make(map[string]bool)
	for _, a := range r.Agentics {
		if a.Veg.Agentic.Kind != "model" {
			continue
		}
		var m agentconfig.Model
		if err := a.Value.Decode(&m); err != nil {
			continue
		}
		m = agents.ResolveModel(r.Agentic.Defaults, r.Agentic.Providers, m)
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
		infos := models.FetchModelInfos(r.Ctx, upstreams)
		r.mu.Lock()
		r.ModelInfos = infos
		r.mu.Unlock()
	}()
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

func (R *Runtime) init() (err error) {
	R.Agentic = agentconfig.NewConfig()
	// err = R.ReadConfig()
	// if err != nil {
	// 	return fmt.Errorf("while reading config: %w", err)
	// }

	err = R.initServices()
	if err != nil {
		return fmt.Errorf("while init'n services: %w", err)
	}

	err = R.initServer()
	if err != nil {
		return fmt.Errorf("while init'n server: %w", err)
	}

	return nil
}

// this needs to be updated to read out of a fs / env
func (R *Runtime) ReadEnvConfig() error {
	// TODO, load agents from multiple locations
	// 1. user
	// 2. project
	// base on workspaceDir, eventually sent by vs code, or git clone in ephemeral dagger

	// user
	// udir := configdir.LocalConfig("veg", "agents")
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
	// fmt.Println("dirs", gdir, cwd, bdir, rdir, adir)
	// formatting so CUE accepts it (cannot be absolute, cannot be without leading ./ or ../)
	if strings.HasPrefix(adir, ".veg/") {
		adir = "./" + adir
	}

	// Maybe we wait for the above until we hook agents into veg runtime and schemas

	// project, based on cwd, but should probably look for a git root

	R.Agentic, err = agents.OldAgenticCUE(adir, R.Models)
	if err != nil {
		err = cuetils.ExpandCueError(err)
		return fmt.Errorf("while loading AgenticCUE:\n%s", err)
	}

	return nil
}

func (R *Runtime) initModels() (err error) {
	for _, a := range R.Agentics {
		if a.Veg.Agentic.Kind == "model" {
			var m agentconfig.Model
			err := a.Value.Decode(&m)
			if err != nil {
				return fmt.Errorf("while decoding'n model %q: %w", a.Value, err)
			}

			m = agents.ResolveModel(R.Agentic.Defaults, R.Agentic.Providers, m)
			switch m.Provider {

			case "openai", "":
				headers := models.NewHeaderConfig(m)
				// limits.SetTokenizer(models.NewHTTPTokenizer(m.Id, m.BaseURL, headers))
				R.Models[m.Name], err = models.OpenAI(R.Ctx, m.Id, m.BaseURL, headers)
				if err != nil {
					return fmt.Errorf("while init'n model %q: %w", m, err)
				}

			default:
				return fmt.Errorf("while init'n model %q, unknown provider: %q", m, m.Provider)

			}

		}
	}

	return nil
}

func (R *Runtime) initServices() error {

	// VEG|RENAME: make this a multi-tier lookup and unify system
	// generally for all the subsystems

	// environment management
	err := environ.Initialize(R.Ctx, R.db)
	if err != nil {
		return fmt.Errorf("while initializing Runtime.EnvironService")
	}

	// session management
	s, err := vegsession.NewSessionServiceGorm(R.db)
	if err != nil {
		return fmt.Errorf("while initializing Runtime.SessionService")
	}
	if err := vegsession.AutoMigrate(s); err != nil {
		return fmt.Errorf("while migrating Runtime.SessionService: %w", err)
	}
	queue, ok := s.(vegsession.PromptQueue)
	if !ok {
		return fmt.Errorf("session service does not implement prompt queue")
	}
	R.S = s
	R.PromptQueue = queue

	return nil
}

func (r *Runtime) initServer() error {
	e := echo.New()
	e.HideBanner = true

	// middleware
	// e.Use(middleware.Logger())
	e.Use(middleware.Recover())

	// routes
	e.GET("/", r.serveWs)

	e.GET("/alive", func(c echo.Context) error {
		return c.String(http.StatusOK, "Hello, World!")
	})
	// TODO metrics & otel

	apiRuntime, err := api.Setup(r.AppName, e, r.S, r.Agentic)
	if err != nil {
		return err
	}

	// save & return
	r.ApiRuntime = apiRuntime

	r.e = e
	return nil
}

func (r *Runtime) BackfillAgentic() error {
	cfg := agentconfig.NewConfig()

	// fmt.Println("Agentics", len(r.Agentics))
	for _, a := range r.Agentics {
		switch a.Veg.Agentic.Kind {
		case "agent":
			var m agentconfig.Agent
			err := a.Value.Decode(&m)
			if err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Agents[name] = m
		case "provider":
			var m agentconfig.Model
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Provider
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Providers[name] = m
		case "model":
			var m agentconfig.Model
			err := a.Value.Decode(&m)
			if err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Models[name] = m
		case "tool":
			var m agentconfig.Tool
			err := a.Value.Decode(&m)
			if err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Tools[name] = m
		case "environ":
			var m agentconfig.Environ
			err := a.Value.Decode(&m)
			if err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Environs[name] = m

		case "defaults":
			var d agentconfig.SessionDefaults
			err := a.Value.Decode(&d)
			if err != nil {
				return err
			}
			cfg.Defaults = d

		case "permissions":
			var p agentconfig.Permissions
			if err := a.Value.Decode(&p); err != nil {
				return err
			}
			cfg.Permissions = p

		case "limits":
			var l agentconfig.Limits
			err := a.Value.Decode(&l)
			if err != nil {
				return err
			}
			cfg.Limits = agentconfig.MergeLimits(cfg.Limits, l)

		case "guidance":
			var g agentconfig.Guidance
			if err := a.Value.Decode(&g); err != nil {
				return err
			}
			cfg.Guidance = agentconfig.MergeGuidance(cfg.Guidance, g)

		case "tokenizer":
			var t agentconfig.TokenizerConfig
			if err := a.Value.Decode(&t); err != nil {
				return err
			}
			cfg.Tokenizer = t

		case "embed":
			switch a.Value.IncompleteKind() {
			// a path->content map
			case cue.StructKind:
				m := make(map[string]string)
				err := a.Value.Decode(&m)
				if err != nil {
					return err
				}
				for k, v := range m {
					t, err := templates.CreateFromString(k, v, templates.Delims{})
					if err != nil {
						fmt.Println("ERROR.RenderInstructions.Create", err)
						return err
					}
					cfg.Templates[k] = t
				}
			}

		}
	}
	prepareTemplates(cfg)

	r.Agentic = cfg
	if err := r.initModels(); err != nil {
		return fmt.Errorf("while init'n models: %w", err)
	}
	resolved := make(map[string]agentconfig.Model, len(cfg.Models))
	for name, m := range cfg.Models {
		resolved[name] = agents.ResolveModel(cfg.Defaults, cfg.Providers, m)
	}
	if err := limits.ConfigureTokenizer(cfg.Tokenizer, resolved); err != nil {
		return err
	}

	// rich per-model metadata (context window, pricing, thinking levels)
	// from the upstreams' /v1/models. Kicked off after the config is
	// assembled so the resolved provider auth reaches the fetch. Never
	// fatal: the TUI falls back to placeholder display for anything
	// missing.
	r.fetchModelInfos()

	// TODO, this needs to be per client / session / workspace
	r.ApiRuntime.Agentic = cfg
	r.ResumeQueuedPrompts()

	// fmt.Printf("%#+v\n", pretty.Formatter(cfg))

	return nil
}

// TODO, we still need to do this, through probably on a per-request basis, or at least with watch/config changes
func prepareTemplates(cfg *agentconfig.Config) error {

	cwd, _ := os.Getwd()
	// todo, also put this on the Session
	dir := filepath.Join(cwd, cfg.EmbedDir)
	glob := filepath.Join(dir, "**/*.*")
	cfg.Templates = templates.NewTemplateMap()
	// fmt.Printf("found %d templates in %q\n", len(config.Templates), dir)
	err := cfg.Templates.ImportFromFolder(glob, dir, templates.Delims{}, nil)
	if err != nil {
		return fmt.Errorf("while loading instruction templates (%s,%s): %w", cwd, cfg.EmbedDir, err)
	}
	// fmt.Printf("found %d templates in %s\n", len(config.Templates), dir)

	for _, T1 := range cfg.Templates {
		for _, T2 := range cfg.Templates {
			if T1.Name == T2.Name {
				continue
			}
			t := T1.T.New(T2.Name)
			_, err := t.Parse(T2.Source)
			if err != nil {
				return fmt.Errorf("while cross registering templates (%s,%s): %w", T1.Name, T2.Name, err)
			}
		}

		// fmt.Println(T1.Name)
		// for _, t := range T1.T.Templates() {
		// 	fmt.Printf(" - %s\n", t.Name())
		// }
	}

	return nil
}
