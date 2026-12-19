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

			// this one ties into src.cue and the weirdness described there
			// env.Dir & {path: "/work/.extern", source: root.src.externDir}


			// env.Dir & {path: "/work/.extern/homelab", source: root.src.verdverm.homelab},
			// env.Dir & {path: "/work/.extern/agentic", source: root.src.verdverm.agentic},
			// env.Dir & {path: "/work/.extern/adk", source: root.src.adk.disk},
			// env.Dir & {path: "/work/.extern/cue", source: root.src.extern.cue},
			// env.Dir & {path: "/work/.extern/dagger", source: root.src.extern.dagger},
			// env.Dir & {path: "/work/.extern/gmd", source: root.src.extern.gmd},
			// env.Dir & {path: "/work/.extern/opencode", source: root.src.extern.oc},
			// env.Dir & {path: "/work/.extern/pi", source: root.src.extern.pi},
			// env.Dir & {path: "/work/.extern/charm/bubble-ssh", source: root.src.extern.charm.bubble_ssh},
			// env.Dir & {path: "/work/.extern/charm/bubble-table", source: root.src.extern.charm.bubble_table},
			// env.Dir & {path: "/work/.extern/charm/bubbles", source: root.src.extern.charm.bubbles},
			// env.Dir & {path: "/work/.extern/charm/bubbletea", source: root.src.extern.charm.bubbletea},
			// env.Dir & {path: "/work/.extern/charm/glamour", source: root.src.extern.charm.glamour},
			// env.Dir & {path: "/work/.extern/charm/lipgloss", source: root.src.extern.charm.lipgloss},
			// env.Dir & {path: "/work/.extern/charm/x", source: root.src.extern.charm.x},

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
			// env.Dir & {path: "/root/.kube", source: secrets.kubecfg},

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
