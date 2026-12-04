package config

import (
	"github.com/verdverm/veg/schemas/env"
)


secrets: {
	dotssh: env.#HostDir & {
		@env(shh-dotssh)
		path: "~/.ssh"
	}
	kubecfg: env.#HostDir & {
		@env(shh-kubecfg)
		path: "~/.kube"
	}

	github: env.#Secret & {
		@env(shh-github)
		name:   "github-api-key"
		source: "VERMBOT_GITHUB_TOKEN" // set this to the token you want to use
	}
}