package runtime

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/verdverm/veg/cmd/veg/flags"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/config"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/infra"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func (R *Runtime) InitServices() error {
	R.dbMu.Lock()
	defer R.dbMu.Unlock()
	if R.DB != nil {
		return nil
	}
	dia := sqlite.Open(config.Veg.DatabaseConn)

	// fmt.Printf("db: %v | %v\n", dia, config.Veg.DatabaseConn)

	// The default gorm logger writes to stdout, which corrupts the TUI, and
	// logs every record-not-found lookup. Log to a file instead and ignore
	// not-found misses.
	dbLogger := gormlogger.Default.LogMode(gormlogger.Silent)
	logPath := filepath.Join(config.Veg.UserDataDir, "gorm.log")
	var logFile *os.File
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
		logFile = f
		dbLogger = gormlogger.New(log.New(f, "\n", log.LstdFlags), gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormlogger.Warn,
			IgnoreRecordNotFoundError: true,
		})
	}

	db, err := gorm.Open(dia, &gorm.Config{Logger: dbLogger})
	if err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return fmt.Errorf("error creating database session service: %w", err)
	}
	R.DB = db
	R.dbLogFile = logFile

	return nil
}

// Close releases shared services owned by the core runtime. It is safe to
// call Close more than once.
func (R *Runtime) Close() error {
	var firstErr error
	if R.agentRT != nil {
		R.agentRT.Close()
		R.agentRT = nil
	}
	R.daggerMu.Lock()
	if R.dagClient != nil {
		if err := R.dagClient.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		R.dagClient = nil
		R.DAG = nil
	}
	R.daggerMu.Unlock()

	R.dbMu.Lock()
	if R.DB != nil {
		if sqlDB, err := R.DB.DB(); err == nil {
			if err := sqlDB.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		R.DB = nil
	}
	if R.dbLogFile != nil {
		if err := R.dbLogFile.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		R.dbLogFile = nil
	}
	R.dbMu.Unlock()
	return firstErr
}

// Needs declares shared services and infra prerequisites to initialize on a
// core Runtime. Infra prerequisites are decomposed into independent peer
// fields (ContainerClient, Registry, DaggerEngine) alongside Database and
// Dagger; Dagger does not implicitly enable them.
type Needs struct {
	ContainerClient bool // container runtime client initialization
	Registry        bool // managed registry container running
	DaggerEngine    bool // Dagger engine container running
	Dagger          bool // shared Dagger client R.DAG
	Database        bool // sqlite R.DB via idempotent InitServices
	Agent           bool // construct AR with Config, DB, session service, and (when Dagger) environ; implies Database
	Env             bool // populate R.Envs (populated by eager Enrich)
}

// Agent returns the core-owned agent runtime (nil unless Needs.Agent was set).
func (R *Runtime) Agent() *aruntime.Runtime {
	return R.agentRT
}

// AgentConfig returns the decoded agentic config populated by Enrich.
func (R *Runtime) AgentConfig() *agentconfig.Config {
	return R.agenticConfig
}

// Enrich performs one eager, unfiltered enrichment pass across all features.
func (R *Runtime) Enrich() error {
	rootModule := ""
	if len(R.BuildInstances) > 0 {
		rootModule = R.BuildInstances[0].Module
	}
	res, err := enrich.All(R.Nodes, enrich.Options{
		Cwd:            R.WorkingDir,
		RootModuleName: rootModule,
		Value:          R.Value,
		Gen: enrich.GenOptions{
			Verbosity:      R.Flags.Verbosity,
			RootModuleName: rootModule,
			CueModuleRoot:  R.CueModuleRoot,
			CueExtractDir:  R.CueExtractDir,
			WorkingDir:     R.WorkingDir,
			CwdToRoot:      R.CwdToRoot,
			DepMapping:     R.DepMapping,
			Diff3FlagSet:   false,
		},
	})
	if err != nil {
		return err
	}
	R.Agentics = res.Agentics
	R.agenticConfig = res.AgenticConfig
	R.Envs = res.Envs
	R.Workflows = res.Flows
	R.Datamodels = res.Datamodels
	R.Generators = res.Generators
	if res.Value.Exists() {
		R.Value = res.Value
	}
	if R.Stats != nil {
		for k, d := range res.Timings {
			R.Stats.Add(k, d)
		}
	}
	return nil
}

// NewWithNeeds constructs a core Runtime and runs the ordered pipeline:
// infra prerequisites and shared services (without AR) -> Load -> Enrich ->
// InitAgent (when needs.Agent is set). The caller owns R.Close().
func NewWithNeeds(entrypoints []string, rflags flags.RootPflagpole, needs Needs) (*Runtime, error) {
	R, err := New(entrypoints, rflags)
	if err != nil {
		return R, err
	}
	if err := R.Init(needs); err != nil {
		R.Close()
		return nil, err
	}
	if err := R.Load(); err != nil {
		R.Close()
		return nil, cuetils.ExpandCueError(err)
	}
	if err := R.Enrich(); err != nil {
		R.Close()
		return nil, err
	}
	if needs.Agent {
		if err := R.InitAgent(); err != nil {
			R.Close()
			return nil, err
		}
	}
	return R, nil
}

// Init initializes the shared services and infra prerequisites requested by
// needs. AR construction is deferred to NewWithNeeds or an explicit InitAgent
// call after Load and Enrich so AR receives the decoded config.
func (R *Runtime) Init(needs Needs) error {
	if needs.Agent {
		needs.Database = true
	}
	if needs.ContainerClient {
		if err := infra.EnsureContainerClient(); err != nil {
			return err
		}
	}
	if needs.Registry {
		if err := infra.EnsureRegistry(); err != nil {
			return err
		}
	}
	if needs.DaggerEngine {
		if err := infra.EnsureDaggerEngine(); err != nil {
			return err
		}
	}
	if needs.Database {
		if err := R.InitServices(); err != nil {
			return err
		}
	}
	if needs.Dagger {
		if err := R.DaggerInit(); err != nil {
			return err
		}
	}
	return nil
}

// InitAgent builds the single core-owned agent runtime from R.AgentConfig and
// R.DB (and optional shared R.DAG). Call after Load, Enrich, and InitServices.
// Idempotent per Runtime.
func (R *Runtime) InitAgent() error {
	if R.agentRT != nil {
		return nil
	}
	if R.DB == nil {
		if err := R.InitServices(); err != nil {
			return err
		}
	}
	cfg := R.AgentConfig()
	if cfg == nil {
		if err := R.Enrich(); err != nil {
			return err
		}
		cfg = R.AgentConfig()
	}
	ar, err := aruntime.NewRuntime(aruntime.Params{
		Ctx:     R.Ctx,
		AppName: "veg",
		DB:      R.DB,
		Config:  cfg,
		Dagger:  R.DAG,
	})
	if err != nil {
		return err
	}
	if err := ar.SetupModels(); err != nil {
		ar.Close()
		return err
	}
	if err := ar.SetupTokenizer(); err != nil {
		ar.Close()
		return err
	}
	ar.StartModelInfoFetch()
	R.agentRT = ar
	return nil
}
