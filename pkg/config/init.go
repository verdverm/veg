package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/verdverm/veg/pkg/consts"
)

func init() {
	Veg = new(VegConfig)

	// Theme defaults, so the TUI always has a full tree to read. Anything the
	// CUE `tui` field sets overwrites these.
	Veg.Tui = DefaultTui()

	// Web defaults, matching schemas/web.#Web. Anything the CUE `web` field
	// sets overwrites these.
	Veg.Web = DefaultWeb()

	configDir, err := os.UserConfigDir()
	if err != nil {
		fmt.Println("WARN: unable to find user config dir:", err)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		fmt.Println("WARN: unable to find user cache dir:", err)
	}

	// Directory Settings
	// we don't actually use this yet, so let's not every set it either
	// Veg.SysDataDir = os.Getenv(consts.VEG_SYS_DATA_DIR_VAR)
	// if Veg.SysDataDir == "" {
	// 	Veg.SysDataDir = consts.VEG_SYS_DATA_DIR_VAR
	// }
	Veg.UserDataDir = os.Getenv(consts.VEG_USER_DATA_DIR_VAR)
	if Veg.UserDataDir == "" {
		Veg.UserDataDir = filepath.Join(configDir, "veg", "data")
	}

	// Database Settings
	Veg.DatabaseType = os.Getenv(consts.VEG_DATABASE_TYPE_VAR)
	if Veg.DatabaseType == "" {
		Veg.DatabaseType = consts.VEG_DATABASE_TYPE_DEFAULT
	}
	Veg.DatabaseConn = os.Getenv(consts.VEG_DATABASE_CONN_VAR)
	if Veg.DatabaseConn == "" {
		Veg.DatabaseConn = filepath.Join(Veg.UserDataDir, consts.VEG_DATABASE_CONN_DEFAULT)
	}

	// Registry Settings
	Veg.RegistryManaged = boolEnv(consts.VEG_REGISTRY_MANAGED_VAR, true)
	Veg.RegistryInsecure = boolEnv(consts.VEG_REGISTRY_INSECURE_VAR, true)
	Veg.RegistryHost = os.Getenv(consts.VEG_REGISTRY_HOST_VAR)
	if Veg.RegistryHost == "" {
		Veg.RegistryHost = consts.VEG_REGISTRY_HOST_DEFAULT
	}
	Veg.RegistryDaggerHost = os.Getenv(consts.VEG_REGISTRY_DAGGER_HOST_VAR)
	if Veg.RegistryDaggerHost == "" {
		Veg.RegistryDaggerHost = consts.VEG_REGISTRY_DAGGER_HOST_DEFAULT
	}
	Veg.RegistryData = os.Getenv(consts.VEG_REGISTRY_DATA_VAR)
	if Veg.RegistryData == "" {
		Veg.RegistryData = filepath.Join(cacheDir, "veg", "data", "registry")
	}

	// Dagger Settings
	Veg.DaggerEngineConfig = os.Getenv(consts.VEG_DAGGER_ENGINE_CONFIG_VAR)
	if Veg.DaggerEngineConfig == "" {
		// todo, look for multiple formats
		Veg.DaggerEngineConfig = filepath.Join(configDir, "veg", "dagger-engine.json")
	}

	os.MkdirAll(filepath.Join(configDir, "veg"), 0755)
	os.MkdirAll(filepath.Join(cacheDir, "veg"), 0755)
	os.MkdirAll(Veg.UserDataDir, 0755)
	os.MkdirAll(Veg.RegistryData, 0755)

}

// boolEnv reads a boolean environment variable, falling back to def when
// unset or unparseable.
func boolEnv(name string, def bool) bool {
	if v := os.Getenv(name); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
