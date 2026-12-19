package config

import (
	"github.com/verdverm/veg/schemas/env"
)

secrets: {
	dotssh: env.#HostDir & {
		@env(shh-dotssh)
		path:    "~/.ssh"
		include: ["id_ed25519_veg*"]
	}
	kubecfg: env.#HostDir & {
		@env(shh-kubecfg)
		path: "~/.kube"
	}

	exa: env.#Secret & {
		@env(shh-exa)
		name:   "exa-api-key"
		source: "EXA_API_KEY" // set this to the token you want to use
	}

	tavily: env.#Secret & {
		@env(shh-tavily)
		name:   "tavily-api-key"
		source: "TAVILY_API_KEY" // set this to the token you want to use
	}

	github: env.#Secret & {
		@env(shh-github)
		name:   "github-api-key"
		source: "VERMBOT_GITHUB_TOKEN" // set this to the token you want to use
	}

	// raw content, no host reads (nothing secret here)
	gitconfig: env.File & {
		path: "/root/.gitconfig"
		content: """
			[user]
				name = verdverm
				email = veg@verdverm.ai
			[core]
				sshCommand = ssh -F /root/.ssh/config
			"""
	}

	sshconfig: env.File & {
		path: "/root/.ssh/config"
		content: """
			Host github.com
			  HostName github.com
			  User git
			  IdentityFile ~/.ssh/id_ed25519_veg
			  IdentitiesOnly yes
			  StrictHostKeyChecking accept-new
			  UserKnownHostsFile ~/.ssh/known_hosts
			"""
		permissions: 0o600
	}
}
