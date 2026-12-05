package consts

// Directory Settings
const VEG_SYS_DATA_DIR_VAR = "VEG_SYS_DATA_DIR"
const VEG_USER_DATA_DIR_VAR = "VEG_USER_DATA_DIR"
const VEG_SYS_DATA_DIR_DEFAULT = "/var/lib/veg/data"
const VEG_REPO_LOCAL_PATH = `.veg`

// Database settings
const VEG_DATABASE_TYPE_VAR = "VEG_DATABASE_TYPE"
const VEG_DATABASE_TYPE_DEFAULT = "sqlite"
const VEG_DATABASE_CONN_VAR = "VEG_DATABASE_CONN"
const VEG_DATABASE_CONN_DEFAULT = "veg.db"

// Registry settings
//
// Two addresses are tracked because the registry client (veg process, crane)
// and the Dagger engine may resolve the registry differently:
//   - VEG_REGISTRY_HOST: client-side address, used in canonical environment
//     URIs, database records, and crane/HTTP calls. Default: localhost:5000
//   - VEG_REGISTRY_DAGGER_HOST: address as resolved from inside the Dagger
//     engine, used for Publish/From and engine.json. Default: host.docker.internal:5000
//
// For a remote registry, set both to the same address, VEG_REGISTRY_MANAGED=false,
// and VEG_REGISTRY_INSECURE=false when it serves TLS.
const VEG_REGISTRY_DEFAULT_CONTAINER_NAME = "veg-registry"
const VEG_REGISTRY_DEFAULT_IMAGE = "registry:3"
const VEG_REGISTRY_MANAGED_VAR = "VEG_REGISTRY_MANAGED"
const VEG_REGISTRY_HOST_VAR = "VEG_REGISTRY_HOST"
const VEG_REGISTRY_HOST_DEFAULT = "localhost:5000"
const VEG_REGISTRY_DAGGER_HOST_VAR = "VEG_REGISTRY_DAGGER_HOST"
const VEG_REGISTRY_DAGGER_HOST_DEFAULT = "host.docker.internal:5000"
const VEG_REGISTRY_INSECURE_VAR = "VEG_REGISTRY_INSECURE"
const VEG_REGISTRY_DATA_VAR = "VEG_REGISTRY_DATA"

// Dagger settings
const VEG_DAGGER_ENGINE_DEFAULT_CONTAINER_NAME = "veg-dagger-engine"
const VEG_DAGGER_ENGINE_DEFAULT_IMAGE = "registry.dagger.io/engine:v1.0.0-beta.28"
const VEG_DAGGER_ENGINE_CONFIG_VAR = "VEG_DAGGER_ENGINE_CONFIG"

// VEG_DAGGER_ENGINE_CONFIG_TEMPLATE is formatted with the Dagger-side
// registry host and its http (insecure) flag.
const VEG_DAGGER_ENGINE_CONFIG_TEMPLATE = `
{
  "registries": {
    "%s": {
      "http": %t
    }
  },
  "gc": {
    "enabled": true,
    "reservedSpace": "50GB",
    "maxUsedSpace": "100GB",
    "minFreeSpace": "5GB"
  }
}
`

// Formatter settings

// Agentic Settings
const VEG_DEFAULT_USER = "tony"
const VEG_USER_HEADER = "X-Veg-User"
