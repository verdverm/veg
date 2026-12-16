package lang

import (
	"github.com/verdverm/veg/catalogs/env/bases"
	// "github.com/verdverm/veg/catalogs/env/utils"
	"github.com/verdverm/veg/schemas/env"
)

lean: {
	#ver: string | *"4.37.0"

	#goos:   string | *flags.goos
	#goarch: string | *flags.arch

	defaultSteps: [
		// any env vars?
		// with cache
		install.tools,
	]

	install: {
		tools: [
			env.Sh & {

				_name: string
				if #goarch == "amd64" {
					_name: "lean-\(#ver)-\(#goos)"
				}
				if #goarch == "arm64" {
					_name: "lean-\(#ver)-\(#goos)_aarch64"
				}
				_file: "\(_name).tar.zst"

				_src: "https://github.com/leanprover/lean4/releases/download/v\(#ver)/\(_file)"

				script: """
					cd /tmp
					wget -q \(_src)
					tar -xf \(_file)
					cd \(_name)/bin
					mv \
						lake \
						lean \
						lean-beam \
						lean-beam-mcp \
						leanc \
						leanchecker \
						leanmake \
						/usr/local/bin/
					rm -rf /tmp/*
					"""
			},
		]
	}

	ctr: {

		// base container with cue binary
		base: env.#Container & {
			@env(pack-lang-lean-ctr-base)
			from:  bases.debian13.minimal
			steps: [defaultSteps]
		}
	}
}
