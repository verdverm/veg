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
	adk: {
		disk: env.#HostDir & {@env(src-adk-disk), path: flags.adk}
		fork: env.#GitRepo & {@env(src-adk-fork), url: "https://github.com/verdverm/adk-go", ref: "veg", depth: -1, includeTags: true}
	}
	// perhaps we should assemble a single dir here, both nested groups, so we don't have to repeat
	extern: {
		// make this a nested field "core" so we have consistent handling
		cue:    env.#GitRepo & {url: "https://github.com/cue-lang/cue", ref: "master", depth: -1, includeTags: true}
		dagger: env.#GitRepo & {url: "https://github.com/dagger/dagger", ref: "main", depth: -1, includeTags: true}
		gmd:    env.#GitRepo & {url: "https://github.com/verdverm/gmd", ref: "main", depth: -1}
		oc:     env.#GitRepo & {url: "https://github.com/anomalyco/opencode", ref: "dev", depth: -1, includeTags: true}
		pi:     env.#GitRepo & {url: "https://github.com/earendil-works/pi", ref: "main", depth: -1, includeTags: true}
		lean: {
			lean4:       env.#GitRepo & {url: "https://github.com/leanprover/lean4", ref: "master", depth: -1, includeTags: true}
			manual:      env.#GitRepo & {url: "https://github.com/leanprover/reference-manual", ref: "main", depth: -1, includeTags: true}
			book:        env.#GitRepo & {url: "https://github.com/leanprover/theorem_proving_in_lean4", ref: "master", depth: -1, includeTags: true}
			skills:      env.#GitRepo & {url: "https://github.com/leanprover/skills", ref: "main", depth: -1, includeTags: true}
			cslib:       env.#GitRepo & {url: "https://github.com/leanprover/cslib", ref: "main", depth: -1, includeTags: true}
			aesop:       env.#GitRepo & {url: "https://github.com/leanprover-community/aesop", ref: "master", depth: -1, includeTags: true}
			batteries:   env.#GitRepo & {url: "https://github.com/leanprover-community/batteries", ref: "main", depth: -1, includeTags: true}
			veil:        env.#GitRepo & {url: "https://github.com/verse-lab/veil", ref: "main", depth: -1, includeTags: true}
			velvet:      env.#GitRepo & {url: "https://github.com/verse-lab/velvet", ref: "main", depth: -1, includeTags: true}
			colean:      env.#GitRepo & {url: "https://github.com/verse-lab/colean", ref: "main", depth: -1, includeTags: true}
			inveil:      env.#GitRepo & {url: "https://github.com/verse-lab/InVeil", ref: "main", depth: -1, includeTags: true}
			lemmascript: env.#GitRepo & {url: "https://github.com/midspiral/LemmaScript", ref: "main", depth: -1, includeTags: true}
		}
		quint: {
			quint:   env.#GitRepo & {url: "https://github.com/quint-co/quint", ref: "master", depth: -1, includeTags: true}
			choreo:  env.#GitRepo & {url: "https://github.com/quint-co/choreo", ref: "master", depth: -1, includeTags: true}
			llmkit:  env.#GitRepo & {url: "https://github.com/quint-co/quinit-llm-kit", ref: "master", depth: -1, includeTags: true}
			connect: env.#GitRepo & {url: "https://github.com/quint-co/connect", ref: "master", depth: -1, includeTags: true}
		}
		charm: {
			bubble_ssh:   env.#GitRepo & {url: "https://github.com/muhamm-ad/bubble-ssh", ref: "main", depth: -1, includeTags: true}
			bubble_table: env.#GitRepo & {url: "https://github.com/Evertras/bubble-table", ref: "main", depth: -1, includeTags: true}
			bubbles:      env.#GitRepo & {url: "https://github.com/charmbracelet/bubbles", ref: "main", depth: -1, includeTags: true}
			bubbletea:    env.#GitRepo & {url: "https://github.com/charmbracelet/bubbletea", ref: "main", depth: -1, includeTags: true}
			glamour:      env.#GitRepo & {url: "https://github.com/charmbracelet/glamour", ref: "main", depth: -1, includeTags: true}
			lipgloss:     env.#GitRepo & {url: "https://github.com/charmbracelet/lipgloss", ref: "main", depth: -1, includeTags: true}
			x:            env.#GitRepo & {url: "https://github.com/charmbracelet/x", ref: "main", depth: -1, includeTags: true}
		}
	}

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
