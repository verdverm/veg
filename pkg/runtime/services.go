package runtime

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/verdverm/veg/pkg/config"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func (R *Runtime) InitServices() error {
	// fmt.Println("InitDB")
	// // open comms to the db
	dia := sqlite.Open(config.Veg.DatabaseConn)

	// fmt.Printf("db: %v | %v\n", dia, config.Veg.DatabaseConn)

	// The default gorm logger writes to stdout, which corrupts the TUI, and
	// logs every record-not-found lookup. Log to a file instead and ignore
	// not-found misses.
	dbLogger := gormlogger.Default.LogMode(gormlogger.Silent)
	logPath := filepath.Join(config.Veg.UserDataDir, "gorm.log")
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
		dbLogger = gormlogger.New(log.New(f, "\n", log.LstdFlags), gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormlogger.Warn,
			IgnoreRecordNotFoundError: true,
		})
	}

	db, err := gorm.Open(dia, &gorm.Config{Logger: dbLogger})
	if err != nil {
		return fmt.Errorf("error creating database session service: %w", err)
	}
	R.DB = db

	return nil
}
