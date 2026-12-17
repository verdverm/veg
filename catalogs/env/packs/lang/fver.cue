package lang

import (
	"strings"

	"github.com/verdverm/veg/catalogs/env/bases"
	"github.com/verdverm/veg/schemas/env"
)

lean: {
	#ver: string | *"4.37.0"

	#goos:   string | *flags.goos
	#goarch: string | *flags.arch

	// the release tarball is a full prefix (bin, lib/lean, include, share) and
	// bin/lean has RUNPATH $ORIGIN/../lib:$ORIGIN/../lib/lean, so the binaries
	// must stay in the prefix rather than being moved to /usr/local/bin
	_prefix: "/opt/lean/lean-\(#ver)"

	// user facing CLIs, symlinked into /usr/local/bin. clang, ld.lld, llvm-ar
	// and the rest stay in the prefix so they never shadow a system install;
	// lake invokes them by absolute prefix path.
	_bins: [
		"lean",
		"lake",
		"lean-beam",
		"lean-beam-mcp",
		"leanc",
		"leanchecker",
		"leanmake",
	]

	defaultSteps: [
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

				_bin: strings.Join(_bins, " ")

				script: """
					set -euo pipefail
					cd /tmp
					wget -q \(_src)
					mkdir -p \(_prefix)
					tar --zstd -xf \(_file) -C \(_prefix) --strip-components=1
					for b in \(_bin); do
						ln -sf \(_prefix)/bin/$b /usr/local/bin/$b
					done
					rm -f \(_file)
					lean --version
					"""
			},
		]
	}

	ctr: {

		// base container with lean toolchain
		base: env.#Container & {
			@env(pack-lang-lean-ctr-base)
			from:  bases.debian13.minimal
			steps: [defaultSteps]
		}
	}
}

quint: {
	#ver: string | *"0.35.0"
	#ever: string | *"0.8.0"

	#goos:   string | *flags.goos
	#goarch: string | *flags.arch



	defaultSteps: [
		install.tools,
	]

	install: {
		tools: [
			env.Sh & {

				_file: "quint-linux-\(#goarch)"

				_src: "https://github.com/quint-co/quint/releases/download/v\(#ver)/\(_file)"

				script: """
					set -euo pipefail
					cd /tmp
					wget -q \(_src)
					chmod +x \(_file)
					mv \(_file) /usr/local/bin/quint
					"""
			},
			env.Sh & {

				_name: string
				if #goarch == "arm64" {
					_name: "quint_evaluator-aarch64-unknown-linux-gnu"
				}
				if #goarch == "amd64" {
					_name: "quint_evaluator-X86_64-unknown-linux-gnu"
				}
				_file: "\(_name).tar.gz"

				_src: "https://github.com/quint-co/quint/releases/download/evaluator%2Fv\(#ever)/\(_file)"

				script: """
					set -euo pipefail
					cd /tmp
					wget -q \(_src)
					tar -xf \(_file)
					mv quint_evaluator /usr/local/bin
					"""
			},
		]
	}

	ctr: {

		// base container with lean toolchain
		base: env.#Container & {
			@env(pack-lang-lean-ctr-base)
			from:  bases.debian13.minimal
			steps: [defaultSteps]
		}
	}
}
