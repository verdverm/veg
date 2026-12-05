package config

var Veg *VegConfig

type VegConfig struct {
	// Tui holds the presentation configuration loaded from the CUE `tui` field.
	Tui Tui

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
