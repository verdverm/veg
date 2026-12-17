package config

import (
	"strings"

	"github.com/verdverm/veg/schemas/env"
)

src: {
	repo: env.#GitRepo & {
		@env(src-veg-repo)

		// name: string | *"repo"
		url:         flags.repo
		ref:         string | *flags.ref
		depth:       0
		includeTags: true
	}
	disk: env.#HostDir & {
		@env(src-veg-disk)

		// name: string | *"disk"
		path:      flags.disk
		gitignore: true
	}
	verdverm: {
		homelab: env.#HostDir & {@env(src-homelab-disk), path: "../homelab"}
		agentic: env.#HostDir & {@env(src-homelab-disk), path: "../agentic"}
	}
	// perhaps we should assemble a single dir here, both nested groups, so we don't have to repeat
	extern: {
		adk:    env.#GitRepo & {@env(src-adk-fork), url: "https://github.com/verdverm/adk-go", ref: "patches", depth: -1, includeTags: true}
		cue:    env.#GitRepo & {url: "https://github.com/cue-lang/cue", ref: "v0.18.1"}
		dagger: env.#GitRepo & {url: "https://github.com/dagger/dagger", ref: "v1.0.0-beta.32"}
		gmd:    env.#GitRepo & {url: "https://github.com/verdverm/gmd", ref: "main"}
		charm: {
			bubble_ssh:   env.#GitRepo & {url: "https://github.com/muhamm-ad/bubble-ssh", ref: "main"}
			bubble_table: env.#GitRepo & {url: "https://github.com/Evertras/bubble-table", ref: "main"}
			bubbles:      env.#GitRepo & {url: "https://github.com/charmbracelet/bubbles", ref: "main"}
			bubbletea:    env.#GitRepo & {url: "https://github.com/charmbracelet/bubbletea", ref: "main"}
			glamour:      env.#GitRepo & {url: "https://github.com/charmbracelet/glamour", ref: "main"}
			lipgloss:     env.#GitRepo & {url: "https://github.com/charmbracelet/lipgloss", ref: "main"}
			x:            env.#GitRepo & {url: "https://github.com/charmbracelet/x", ref: "main"}
		}
		verai: {
			lean:   {
				lean4: env.#GitRepo & {url: "https://github.com/leanprover/lean4", ref: "master"}
				manual: env.#GitRepo & {url: "https://github.com/leanprover/reference-manual", ref: "main"}
				cslib: env.#GitRepo & {url: "https://github.com/leanprover/cslib", ref: "main"}
				book: env.#GitRepo & {url: "https://github.com/leanprover/theorem_proving_in_lean4", ref: "master"}
				skills: env.#GitRepo & {url: "https://github.com/leanprover/skills", ref: "main"}
				aesop: env.#GitRepo & {url: "https://github.com/leanprover-community/aesop", ref: "master"}
				batteries: env.#GitRepo & {url: "https://github.com/leanprover-community/batteries", ref: "main"}
				veil:        env.#GitRepo & {url: "https://github.com/verse-lab/veil", ref: "main"}
				velvet:      env.#GitRepo & {url: "https://github.com/verse-lab/velvet", ref: "main"}
				colean:      env.#GitRepo & {url: "https://github.com/verse-lab/colean", ref: "main"}
				inveil:      env.#GitRepo & {url: "https://github.com/verse-lab/InVeil", ref: "main"}
				lemmascript: env.#GitRepo & {url: "https://github.com/midspiral/LemmaScript", ref: "main"}
			}		
			quint: {
				quint:   env.#GitRepo & {url: "https://github.com/quint-co/quint", ref: "master"}
				choreo:  env.#GitRepo & {url: "https://github.com/quint-co/choreo", ref: "master"}
				llmkit:  env.#GitRepo & {url: "https://github.com/quint-co/quinit-llm-kit", ref: "master"}
				connect: env.#GitRepo & {url: "https://github.com/quint-co/connect", ref: "master"}
			}
		}
	}
	externDirSteps: [
		// core
		env.Dir & {path: "/work/.extern/homelab", source: verdverm.homelab},
		env.Dir & {path: "/work/.extern/agentic", source: verdverm.agentic},
		env.Dir & {path: "/work/.extern/adk", source: extern.adk},
		env.Dir & {path: "/work/.extern/cue", source: extern.cue},
		env.Dir & {path: "/work/.extern/dagger", source: extern.dagger},
		env.Dir & {path: "/work/.extern/gmd", source: extern.gmd},
		// charm
		env.Dir & {path: "/work/.extern/charm/bubble-ssh", source: extern.charm.bubble_ssh},
		env.Dir & {path: "/work/.extern/charm/bubble-table", source: extern.charm.bubble_table},
		env.Dir & {path: "/work/.extern/charm/bubbles", source: extern.charm.bubbles},
		env.Dir & {path: "/work/.extern/charm/bubbletea", source: extern.charm.bubbletea},
		env.Dir & {path: "/work/.extern/charm/glamour", source: extern.charm.glamour},
		env.Dir & {path: "/work/.extern/charm/lipgloss", source: extern.charm.lipgloss},
		env.Dir & {path: "/work/.extern/charm/x", source: extern.charm.x},
		// formal verifications
		env.Dir & {path: "/work/.extern/verai/lean/lean4", source: extern.verai.lean.lean4},
		env.Dir & {path: "/work/.extern/verai/lean/manual", source: extern.verai.lean.manual},
		env.Dir & {path: "/work/.extern/verai/lean/cslib", source: extern.verai.lean.cslib},
		env.Dir & {path: "/work/.extern/verai/lean/book", source: extern.verai.lean.book},
		env.Dir & {path: "/work/.extern/verai/lean/skills", source: extern.verai.lean.skills},
		env.Dir & {path: "/work/.extern/verai/lean/aesop", source: extern.verai.lean.aesop},
		env.Dir & {path: "/work/.extern/verai/lean/batteries", source: extern.verai.lean.batteries},
		env.Dir & {path: "/work/.extern/verai/lean/veil", source: extern.verai.lean.veil},
		env.Dir & {path: "/work/.extern/verai/lean/velvet", source: extern.verai.lean.velvet},
		env.Dir & {path: "/work/.extern/verai/lean/colean", source: extern.verai.lean.colean},
		env.Dir & {path: "/work/.extern/verai/lean/inveil", source: extern.verai.lean.inveil},
		env.Dir & {path: "/work/.extern/verai/lean/lemmascript", source: extern.verai.lean.lemmascript},
		env.Dir & {path: "/work/.extern/verai/quint/quint", source: extern.verai.quint.quint},
		env.Dir & {path: "/work/.extern/verai/quint/choreo", source: extern.verai.quint.choreo},
		env.Dir & {path: "/work/.extern/verai/quint/llmkit", source: extern.verai.quint.llmkit},
		env.Dir & {path: "/work/.extern/verai/quint/connect", source: extern.verai.quint.connect},
	]

	// this works, but seems slower and exposes some weirdness in how we are diong #Dir in veg/env
	// externDir: env.#Dir & {
	// 	sources: [
	// 		env.#Dir & {path: "homelab", sources: [verdverm.homelab]}
	// 		env.#Dir & {path: "agentic", sources: [verdverm.agentic]}
	// 		env.#Dir & {path: "adk", sources: [extern.adk]}
	// 		env.#Dir & {path: "cue", sources: [extern.cue]}
	// 		env.#Dir & {path: "dagger", sources: [extern.dagger]}
	// 		env.#Dir & {path: "gmd", sources: [extern.gmd]}
	// 		env.#Dir & {path: "charm/bubble-ssh", sources: [extern.charm.bubble_ssh]}
	// 		env.#Dir & {path: "charm/bubble-table", sources: [extern.charm.bubble_table]}
	// 		env.#Dir & {path: "charm/bubbles", sources: [extern.charm.bubbles]}
	// 		env.#Dir & {path: "charm/bubbletea", sources: [extern.charm.bubbletea]}
	// 		env.#Dir & {path: "charm/glamour", sources: [extern.charm.glamour]}
	// 		env.#Dir & {path: "charm/lipgloss", sources: [extern.charm.lipgloss]}
	// 		env.#Dir & {path: "charm/x", sources: [extern.charm.x]}
	// 	]
	// }

	// setup code base on flags and value
	code: {@env(src-veg-curr), name: "code"}
	if flags.src == "repo" {code: repo}
	if flags.src == "disk" {code: disk}
	if strings.HasPrefix(flags.src, "https://") {
		code: env.#GitRepo & {url: flags.src, depth: 0, includeTags: true}
	}
	if strings.HasPrefix(flags.src, ".") {
		code: env.#HostDir & {path: flags.src}
	}

	cuemod: env.#Dir & {
		@env(src-cuemod)
		sources: [src.code]
		include: [
			"cue.mod/module.cue",
			// "*.cue", // eventually, when we rework all of ci, use .veg more, and have a root index that imports many things, like a mega package if the user wants
			"schemas",
			"catalogs/env",
			"examples/env",
			"flow/tasks/*.cue",
			"flow/tasks/*/*.cue",
			"pkg/env/common",
			"SECURITY.md",
			"README.md",
			"AGENTS.md",
			"LICENSE",
		]
	}

	extn: {
		vscode: {}
	}
}

host: {
	docker: {
		// get a socket from the host, inception will be painfully slow otherwise
		socket: env.#HostSocket & {
			@env(docker-sock)
			name: "docker-sock"
			path: flags.socket
		}
	}

	kindapi: {
		service: env.#HostService & {
			@env(kindapi-host)
			name:  "kindapi-host"
			host:  "host.docker.internal"
			ports: [{port: 6443}]
		}
	}
}
