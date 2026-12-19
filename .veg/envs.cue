@experiment(aliasv2)
package config

import (
	"github.com/verdverm/veg/schemas/env"
)

let root = self

_reg: root.flags.registry
_ver: "latest"
// _reg: "ghcr.io/verdverm"
// _ver: "v0.7.0-alpha.2"

environs: {
	agent: {
		@agentic(environ)
		name:        "agent"
		description: "optimized image for agents working on veg"
		prompt:      """
		hello from the agent environ, your current working dir is /work - the repo root
		"""
		specValue:   root.ctr.agent
	}

}

ctr: {

	agent: env.#Container & {
		@env()
		#veg: {
			id: "veg-agent"
			metadata: {
				name:        id
				description: "runtime veg-dev, with sockets, but no secrets"
			}
		}
		name: #veg.metadata.name

		from: root.ctr.dev
		steps: [
			// add .extern dirs for reference
			for _,step in root.src.externDirSteps {step}

			// add veg late (not in dev), because it changes frequently
			root.veg.File.linux,

			// add go.mod/sum from somewhere and run `go mod download`

			// config / env stuff
			// _packs.tool.k8s.kind.config,
			// going to switch to k3d / k3s

			// add the socket for inception
			env.UnixSocket & {path: "/var/run/docker.sock", source: root.host.docker.socket},

			// // bind lsp servers, started on demand
			// env.BindService & {service: lang.go.lsp},
			// env.BindService & {service: lang.cue.lsp},
			// env.BindService & {service: lang.node.lsp},
			// env.BindService & {service: lang.python.lsp},

			//
			// Secrets! (shh.cue)
			//

			env.Dir & {path: "/root/.ssh", source: secrets.dotssh},
			env.Dir & {path: "/root/.kube", source: secrets.kubecfg},

			// git hookup (raw content, no secrets)
			secrets.gitconfig,
			secrets.sshconfig,

			env.SecretVars & {
				GH_TOKEN: secrets.github
				EXA_API_KEY: secrets.exa
				TAVILY_API_KEY: secrets.tavily
			},
		]
	}
}
