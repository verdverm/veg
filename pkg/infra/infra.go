package infra

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/verdverm/veg/pkg/config"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/container"
)

var (
	infraMu           sync.Mutex
	containerInitOnce sync.Once
	containerInitErr  error
)

// EnsureContainerClient initializes the container runtime client once.
func EnsureContainerClient() error {
	containerInitOnce.Do(func() {
		containerInitErr = container.InitClient()
	})
	return containerInitErr
}

// EnsureInfra ensures the container client, registry, and Dagger engine.
func EnsureInfra() error {
	infraMu.Lock()
	defer infraMu.Unlock()
	if err := EnsureContainerClient(); err != nil {
		return err
	}
	if err := ensureRegistry(); err != nil {
		return err
	}
	return ensureDagger()
}

// EnsureRegistry ensures the managed registry container is running.
func EnsureRegistry() error {
	infraMu.Lock()
	defer infraMu.Unlock()
	if err := EnsureContainerClient(); err != nil {
		return err
	}
	return ensureRegistry()
}

// EnsureDaggerEngine ensures the Dagger engine container is running.
func EnsureDaggerEngine() error {
	infraMu.Lock()
	defer infraMu.Unlock()
	if err := EnsureContainerClient(); err != nil {
		return err
	}
	return ensureDagger()
}

func ensureRegistry() error {
	// Remote registries are not managed by veg.
	if !config.Veg.RegistryManaged {
		return nil
	}

	name := consts.VEG_REGISTRY_DEFAULT_CONTAINER_NAME
	containers, err := container.GetContainers(name)
	if err != nil {
		return err
	}

	for _, c := range containers {
		for _, n := range c.Names {
			if n == "/"+name || n == name {
				if c.Image != consts.VEG_REGISTRY_DEFAULT_IMAGE {
					fmt.Printf("A new version of %s is available: %s (current: %s)\n", name, consts.VEG_REGISTRY_DEFAULT_IMAGE, c.Image)
				}
				if c.State == "running" {
					return nil
				}
			}
		}
	}

	fmt.Println("Starting veg-registry...")

	port := "5000"
	if _, p, ok := strings.Cut(config.Veg.RegistryHost, ":"); ok {
		port = p
	}

	params := &container.Params{
		Name:    container.Name(name),
		Replace: true,
		Publish: []string{port + ":5000"},
		Restart: "always",
		Volume:  []string{fmt.Sprintf("%s:/var/lib/registry", config.Veg.RegistryData)},
		Env: []string{
			"OTEL_TRACES_EXPORTER=none",
			"REGISTRY_STORAGE_DELETE_ENABLED=true",
			// "REGISTRY_HTTP_SECRET=vegreg",
		},
	}

	return container.StartContainer(consts.VEG_REGISTRY_DEFAULT_IMAGE, params)
}

func ensureDagger() error {
	name := consts.VEG_DAGGER_ENGINE_DEFAULT_CONTAINER_NAME
	containers, err := container.GetContainers(name)
	if err != nil {
		return err
	}

	for _, c := range containers {
		for _, n := range c.Names {
			if n == "/"+name || n == name {
				if c.Image != consts.VEG_DAGGER_ENGINE_DEFAULT_IMAGE {
					fmt.Printf("A new version of %s is available: %s (current: %s)\n", name, consts.VEG_DAGGER_ENGINE_DEFAULT_IMAGE, c.Image)
				}
				if c.State == "running" {
					return nil
				}
			}
		}
	}

	fmt.Printf("Starting %s...\n", name)

	// use existing config if it exists
	enginePath := config.Veg.DaggerEngineConfig
	fmt.Println("looking for config:", enginePath)
	if _, err := os.Stat(enginePath); os.IsNotExist(err) {
		fmt.Println("creating first engine config:", enginePath)
		err = os.MkdirAll(filepath.Dir(enginePath), 0755)
		if err != nil {
			return err
		}
		engineConfig := fmt.Sprintf(consts.VEG_DAGGER_ENGINE_CONFIG_TEMPLATE,
			config.Veg.RegistryDaggerHost, config.Veg.RegistryInsecure)
		err = os.WriteFile(enginePath, []byte(engineConfig), 0644)
		if err != nil {
			return err
		}
	} else {
		fmt.Println("found config at:", enginePath)
	}

	params := &container.Params{
		Name:       container.Name(name),
		Replace:    true,
		Restart:    "always",
		Privileged: true,
		Volume: []string{
			"/var/lib/dagger",
			fmt.Sprintf("%s:/etc/dagger/engine.json", enginePath),
		},
		AddHost: []string{"host.docker.internal:host-gateway"},
	}

	return container.StartContainer(consts.VEG_DAGGER_ENGINE_DEFAULT_IMAGE, params)
}
