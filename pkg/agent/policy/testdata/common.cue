// CUE-driven test matrix for the agent policy package.
//
// The Go driver (cuetrix_test.go) loads `tests` from this package and runs each
// entry against the real policy. Cases are generated with CUE comprehensions:
// axes are values, and widening an axis adds cases without adding lines.
//
// The matrix is split across files by the policy method under test:
//
//	common.cue               expectation vocabulary and the full matrix
//	check_batch.cue          CheckBatch and BatchSize
//	check_session.cue        CheckSession
//	check_model_response.cue CheckModelResponse
//	limit.cue                OutputTokens (limitText)
//	trim.cue                 tool result trimming and TrimSpec
//	guidance.cue             tool result guidance
//	precedence.cue           Authorize filesystem precedence
//	selectors.cue            Authorize tool selector precedence
//	parallel.cue             parallel tool calls in one response
//	leaks.cue                cross-tool selector leaks
//	shell.cue                exec shell features
//	overlaps.cue             overlaps between checks
package testdata

import "list"

// --- expectation vocabulary -------------------------------------------------

// Verdict expectation: any field left unset is not asserted. kind defaults to
// allow so a passing case names only what makes it interesting.
#V: {
	kind:       *"allow" | "filter" | "deny" | "trim" | "stop"
	scope?:     string
	limit?:     string
	rule?:      string
	resource?:  string
	keep?:      int
	remaining?: int
	detailHas?: string
	noticeHas?: string
	noticeNo?:  string
}

// --- the full matrix: one list, concatenated ----------------------------

allTestGroups: [
	batchTests,
	batchGuidanceTests,
	batchSizeTests,
	parallelTests,
	sessionTests,
	responseTests,
	guidanceTests,
	trimTests,
	limitTextTests,
	precedenceTests,
	selectorTests,
	leakTests,
	shellTests,
	overlapTests,
]

tests: list.Concat(allTestGroups)
