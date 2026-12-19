package config

import (
	"github.com/verdverm/veg/schemas/env"
)

// this file defines secrets, but never holds them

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
		content: _gitconfigContent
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

_gitconfigContent: """
[user]
	name = verdverm
	email = veg@verdverm.ai

[core]
	sshCommand = ssh -F /root/.ssh/config

[url "git@github.com:"]
	insteadOf = https://github.com/verdverm/

[alias]
	a = add
	b = branch
	c = commit
	d = diff
	f = fetch
	g = grep
	l = log
	m = merge
	o = checkout
	p = pull
	r = remote
	s = status
	w = whatchanged

	co = checkout

	ds = diff --staged
	dn = diff --name-stat
	dw = diff --word-diff

	lo = log --oneline

	ca = commit --amend
	can = commit --amend --no-edit

	pf = pull --ff-only
	pr = pull --rebase

	rb = rebase
	rbi = rebase --interactive
	rba = rebase --abort
	rbc = rebase --continue
	rbs = rebase --skip

  pub = !"git push --set-upstream origin $(git rev-parse --abbrev-ref HEAD)"

"""