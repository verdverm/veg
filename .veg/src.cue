package config

import (
	"strings"

	"github.com/verdverm/veg/schemas/env"
)

src: {
	repo: env.#GitRepo & {
		@env(src-veg-repo)

		// name: string | *"repo"
		url: flags.repo
		ref: string | *flags.ref
	}
	disk: env.#HostDir & {
		@env(src-veg-disk)

		// name: string | *"disk"
		path:      flags.disk
		gitignore: true
	}
	adk: {
		disk: env.#HostDir & {@env(src-adk-disk), path: flags.adk}
		fork: env.#GitRepo & {@env(src-adk-fork), url: "https://github.com/verdverm/adk-go", ref: "veg"}
	}
	extern: {
		cue: env.#GitRepo & {url: "https://github.com/cue-lang/cue", ref: "master"}
		dagger: env.#GitRepo & {url: "https://github.com/dagger/dagger", ref: "main"}
		gmd: env.#GitRepo & {url: "https://github.com/verdverm/gmd", ref: "main"}
		oc: env.#GitRepo & {url: "https://github.com/anomalyco/opencode", ref: "dev"}
		pi: env.#GitRepo & {url: "https://github.com/earendil-works/pi", ref: "main"}
		charm: {
			bubble_ssh: env.#GitRepo & {url: "https://github.com/muhamm-ad/bubble-ssh", ref: "main"}
			bubble_table: env.#GitRepo & {url: "https://github.com/Evertras/bubble-table", ref: "main"}
			bubbles: env.#GitRepo & {url: "https://github.com/charmbracelet/bubbles", ref: "main"}
			bubbletea: env.#GitRepo & {url: "https://github.com/charmbracelet/bubbletea", ref: "main"}
			bubbleup: env.#GitRepo & {url: "https://github.com/daltonsw/bubbleup", ref: "main"}
			glamour: env.#GitRepo & {url: "https://github.com/charmbracelet/glamour", ref: "main"}
			lipgloss: env.#GitRepo & {url: "https://github.com/charmbracelet/lipgloss", ref: "main"}
			x: env.#GitRepo & {url: "https://github.com/charmbracelet/x", ref: "main"}
		}
	}

	// setup code base on flags and value
	code: {@env(src-veg-curr), name: "code"}
	if flags.src == "repo" {code: repo}
	if flags.src == "disk" {code: disk}
	if strings.HasPrefix(flags.src, "https://") {
		code: env.#GitRepo & {url: flags.src}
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
			name: "kindapi-host"
			host: "host.docker.internal"
			ports: [{port: 6443}]
		}
	}
}
