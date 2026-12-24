package runtime

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/config"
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
}

// Init initializes the shared services requested by needs, running infra
// prerequisites before Database and Dagger.
func (R *Runtime) Init(needs Needs) error {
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

// NewWithNeeds constructs a core Runtime and initializes needs.
func NewWithNeeds(entrypoints []string, rflags flags.RootPflagpole, needs Needs) (*Runtime, error) {
	r, err := New(entrypoints, rflags)
	if err != nil {
		return r, err
	}
	if err := r.Init(needs); err != nil {
		return r, err
	}
	return r, nil
}
