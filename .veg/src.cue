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
	}
	externDirSteps: [
		env.Dir & {path: "/work/.extern/homelab", source: verdverm.homelab},
		env.Dir & {path: "/work/.extern/agentic", source: verdverm.agentic},
		env.Dir & {path: "/work/.extern/adk", source: extern.adk},
		env.Dir & {path: "/work/.extern/cue", source: extern.cue},
		env.Dir & {path: "/work/.extern/dagger", source: extern.dagger},
		env.Dir & {path: "/work/.extern/gmd", source: extern.gmd},
		env.Dir & {path: "/work/.extern/charm/bubble-ssh", source: extern.charm.bubble_ssh},
		env.Dir & {path: "/work/.extern/charm/bubble-table", source: extern.charm.bubble_table},
		env.Dir & {path: "/work/.extern/charm/bubbles", source: extern.charm.bubbles},
		env.Dir & {path: "/work/.extern/charm/bubbletea", source: extern.charm.bubbletea},
		env.Dir & {path: "/work/.extern/charm/glamour", source: extern.charm.glamour},
		env.Dir & {path: "/work/.extern/charm/lipgloss", source: extern.charm.lipgloss},
		env.Dir & {path: "/work/.extern/charm/x", source: extern.charm.x},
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
