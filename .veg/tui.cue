package config

// TUI presentation configuration.
//
// `theme` is a nested tree, one level per TUI area, so views other than the
// agent chat (list, info, and the many other commands that will grow a TUI)
// get their own scope without colliding. All values are ansi-256 color
// indexes.
//
// Every field is optional and defaults to the matching value here; a project
// only writes the ones it wants to change. See pkg/config/tui.go.
tui: {
	// chat history auto-follow: lines above the bottom that still count as
	// being at the bottom. 0 = exact bottom only.
	scroll: nearBottomSlack: 42

	theme: agent: chat: {
		// first line, left to right
		src: 11
		git: {
			// counts render as bare numbers, the colors tell them apart.
			// the +add / -del line numbers reuse the matching files color.
			branch: 28
			files: {
				del: 1
				add: 2
				mod: 178
			}
		}
		title: 13
		status: {
			new:     35
			running: 227
			done:    35
		}

		// second line, left to right
		agent: 39
		model: 45
		env:   48

		// the rest of both lines, plus the summary lines in history
		duration:  15
		tokens:    15
		cacheRate: 15
		cost:      40

		// per-message info line under an agent message
		msg: {
			marker:   15
			cache:    15
			down:     15
			duration: 15
		}

		// per-turn summary line at the end of an agent turn
		turn: stats: 15

		// context-usage percent. Each level is the color once its percentage is
		// reached, blending toward the next level as usage climbs.
		gauge: levels: [
			{pct: 0, color: 38},
			{pct: 25, color: 227},
			{pct: 50, color: 214},
			{pct: 75, color: 202},
		]
	}
}
