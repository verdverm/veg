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
	for short in ["dev", "veg"] {
		(short): {
			@agentic(environ)
			name:        "veg-\(short)"
			description: "our veg-\(short) image for self & agents"
			spec: {
				from: "\(_reg)/veg-\(short):\(_ver)"
			}
		}
	}

	agent: {
		@agentic(environ)
		name:        "veg-agent"
		description: "optimized image for working on / with veg"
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
			env.Dir & {path: "/work/.extern/adk", source: root.src.adk.disk},
			env.Dir & {path: "/work/.extern/cue", source: root.src.extern.cue},
			env.Dir & {path: "/work/.extern/dagger", source: root.src.extern.dagger},
			env.Dir & {path: "/work/.extern/opencode", source: root.src.extern.oc},
			env.Dir & {path: "/work/.extern/pi", source: root.src.extern.pi},
			env.Dir & {path: "/work/.extern/charm/bubbles", source: root.src.extern.charm.bubbles},
			env.Dir & {path: "/work/.extern/charm/bubbletea", source: root.src.extern.charm.bubbletea},
			env.Dir & {path: "/work/.extern/charm/glamour", source: root.src.extern.charm.glamour},
			env.Dir & {path: "/work/.extern/charm/lipgloss", source: root.src.extern.charm.lipgloss},
			env.Dir & {path: "/work/.extern/charm/reflow", source: root.src.extern.charm.reflow},
			env.Dir & {path: "/work/.extern/charm/x", source: root.src.extern.charm.x},

			// add veg late (not in dev), because it changes frequently
			root.veg.File.linux,

			// add go.mod/sum from somewhere and run `go mod download`

			// config / env stuff
			// _packs.tool.k8s.kind.config,
			// going to switch to k3d / k3s

			// add the socket for inception
			// env.UnixSocket & {path: "/var/run/docker.sock", source: root.host.docker.socket},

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
			},
		]
	}
}
