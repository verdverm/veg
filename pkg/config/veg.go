package config

var Veg *VegConfig

type VegConfig struct {
	Tui Tui
	Web Web

	SysDataDir  string
	UserDataDir string

	DatabaseType string
	DatabaseConn string

	RegistryManaged    bool
	RegistryInsecure   bool
	RegistryHost       string
	RegistryDaggerHost string
	RegistryData       string
	DaggerEngineConfig string
}
