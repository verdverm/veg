// Exec shell policy: feature gates, adversarial syntax, pattern effects, batches.
package testdata

// --- feature gates: every flag swept disabled vs enabled --------------------
// Each row turns exactly one feature on with every other feature left off.
// A permissive exec regexp isolates feature checks from pattern matching.

shellFeatures: [
	{n: "heredoc", flag: "allowHeredocs", s: "cat <<EOF\nhello\nEOF", why: "heredocs are not allowed"},
	{n: "heredoc_strip_tabs", flag: "allowHeredocs", s: "cat <<-EOF\n\thello\nEOF", why: "heredocs are not allowed"},
	{n: "here_string", flag: "allowInputRedirects", s: "cat <<< 'hello'", why: "input redirections are not allowed"},
	{n: "cmd_subst_dollar", flag: "allowCommandSubstitution", s: "echo $(date)", why: "command substitution is not allowed"},
	{n: "cmd_subst_backtick", flag: "allowCommandSubstitution", s: "echo `date`", why: "command substitution is not allowed"},
	{n: "proc_subst_in", flag: "allowProcessSubstitution", s: "cat <(echo x)", why: "process substitution is not allowed"},
	{n: "proc_subst_out", flag: "allowProcessSubstitution", s: "tee >(out)", why: "process substitution is not allowed"},
	{n: "subshell", flag: "allowSubshells", s: "(echo x)", why: "subshells and command groups are not allowed"},
	{n: "group_braces", flag: "allowSubshells", s: "{ echo x; }", why: "subshells and command groups are not allowed"},
	{n: "if_clause", flag: "allowControlFlow", s: "if true; then echo x; fi", why: "control flow is not allowed"},
	{n: "until_clause", flag: "allowControlFlow", s: "until false; do echo x; done", why: "control flow is not allowed"},
	{n: "for_clause", flag: "allowControlFlow", s: "for x in a b; do echo x; done", why: "control flow is not allowed"},
	{n: "while_clause", flag: "allowControlFlow", s: "while false; do echo x; done", why: "control flow is not allowed"},
	{n: "case_clause", flag: "allowControlFlow", s: "case x in x) echo x;; esac", why: "control flow is not allowed"},
	{n: "function_decl", flag: "allowFunctions", s: "f() { echo x; }", why: "function declarations are not allowed"},
	{n: "background_amp", flag: "allowBackground", s: "echo x &", why: "background jobs are not allowed"},
	{n: "pipeline", flag: "allowPipelines", s: "echo x | cat", why: "pipelines are not allowed"},
	{n: "pipeline_stderr", flag: "allowPipelines", s: "echo x |& cat", why: "pipelines are not allowed"},
	{n: "and_list", flag: "allowAndOr", s: "true && echo x", why: "AND/OR lists are not allowed"},
	{n: "or_list", flag: "allowAndOr", s: "false || echo x", why: "AND/OR lists are not allowed"},
	{n: "sequence_semi", flag: "allowSequences", s: "echo x; echo y", why: "command sequences are not allowed"},
	{n: "sequence_newline", flag: "allowSequences", s: "echo x\necho y", why: "command sequences are not allowed"},
	{n: "redirect_input", flag: "allowInputRedirects", s: "cat <in.txt", why: "input redirections are not allowed"},
	{n: "redirect_input_output_fd", flag: "allowInputRedirects", s: "cat 0<in.txt", why: "input redirections are not allowed"},
	{n: "redirect_inout", flag: "allowInputRedirects", s: "cat <>io.txt", why: "input redirections are not allowed"},
	{n: "redirect_output", flag: "allowOutputRedirects", s: "echo x >out.txt", why: "output redirections are not allowed"},
	{n: "redirect_append", flag: "allowOutputRedirects", s: "echo x >>out.txt", why: "output redirections are not allowed"},
	{n: "redirect_clobber", flag: "allowOutputRedirects", s: "echo x >|out.txt", why: "output redirections are not allowed"},
	{n: "redirect_dup_stderr", flag: "allowOutputRedirects", s: "echo x 2>&1", why: "output redirections are not allowed"},
	{n: "redirect_all_streams", flag: "allowOutputRedirects", s: "echo x &>out.txt", why: "output redirections are not allowed"},
	{n: "arithmetic_expand", flag: "allowArithmetic", s: "echo $((1 + 1))", why: "arithmetic expansion is not allowed"},
	{n: "param_expand_braces", flag: "allowExpansions", s: "echo ${HOME}", why: "variable expansion is not allowed"},
	{n: "param_expand_plain", flag: "allowExpansions", s: "echo $HOME", why: "variable expansion is not allowed"},
	{n: "param_assign_expand", flag: "allowExpansions", s: "X=$HOME", why: "variable expansion is not allowed"},
	{n: "eval_builtin", flag: "allowEvaluation", s: "eval echo x", why: "shell evaluation is not allowed"},
	{n: "exec_builtin", flag: "allowEvaluation", s: "exec echo x", why: "shell evaluation is not allowed"},
	{n: "source_builtin", flag: "allowEvaluation", s: "source file.sh", why: "shell evaluation is not allowed"},
	{n: "dot_builtin", flag: "allowEvaluation", s: ". file.sh", why: "shell evaluation is not allowed"},
]

shellFeatureSweepTests: [for f in shellFeatures for on in [false, true] {
	name: "shell_feat_\(f.flag)_\(f.n)_on\(on)"
	policy: permissions: exec: {
		features: {"\(f.flag)": on}
		patterns: [["(?s).*", "allow"]]
	}
	call: {op: "authorize", tool: "exec", resource: f.s}
	expect: {
		if on {
			kind: "allow"
		}
		if !on {
			kind:     "deny"
			rule:     "<invalid shell script>"
			detailHas: f.why
		}
	}
}]

// allowRedirections is the umbrella switch for input and output redirects.
shellUmbrellaRedirTests: [for s in ["cat <in", "echo x >out", "cat <>io", "cat <<< 'x'"] {
	name: "shell_umbrella_redir_\(s)"
	policy: permissions: exec: {
		features: allowRedirections: true
		patterns: [["(?s).*", "allow"]]
	}
	call:   {op: "authorize", tool: "exec", resource: s}
	expect: kind: "allow"
}]

// Narrow flags must never unlock sibling constructs.
shellCrossFlagDenials: [
	{n: "input_flag_no_output", f: {allowInputRedirects: true}, s: "echo x >out", why: "output redirections are not allowed"},
	{n: "output_flag_no_input", f: {allowOutputRedirects: true}, s: "cat <in", why: "input redirections are not allowed"},
	{n: "output_flag_no_append_all", f: {allowOutputRedirects: true}, s: "cat <> inout", why: "input redirections are not allowed"},
	{n: "input_flag_no_herestring_output", f: {allowInputRedirects: true}, s: "echo x >out", why: "output redirections are not allowed"},
	{n: "pipe_flag_no_andor", f: {allowPipelines: true}, s: "true && echo x", why: "AND/OR lists are not allowed"},
	{n: "pipe_flag_no_seq", f: {allowPipelines: true}, s: "echo x | cat; echo y", why: "command sequences are not allowed"},
	{n: "andor_flag_no_pipe", f: {allowAndOr: true}, s: "echo x | cat", why: "pipelines are not allowed"},
	{n: "subshell_no_control_flow", f: {allowSubshells: true}, s: "(if true; then echo x; fi)", why: "control flow is not allowed"},
	{n: "subshell_no_bg", f: {allowSubshells: true}, s: "(echo x &)", why: "background jobs are not allowed"},
	{n: "group_no_bg", f: {allowSubshells: true}, s: "{ echo x & }", why: "background jobs are not allowed"},
	{n: "group_no_seq", f: {allowSubshells: true}, s: "{ echo x; echo y; }", why: "command sequences are not allowed"},
	{n: "subshell_no_seq", f: {allowSubshells: true}, s: "(echo x; echo y)", why: "command sequences are not allowed"},
	{n: "control_flow_no_seq_body", f: {allowControlFlow: true}, s: "if true; then echo x; echo y; fi", why: "command sequences are not allowed"},
	{n: "cmdsubst_no_seq_inner", f: {allowCommandSubstitution: true}, s: "echo $(echo a; echo b)", why: "command sequences are not allowed"},
	{n: "cmdsubst_no_bg_inner", f: {allowCommandSubstitution: true}, s: "echo $(sleep 1 &)", why: "background jobs are not allowed"},
	{n: "cmdsubst_no_pipe_inner", f: {allowCommandSubstitution: true}, s: "echo $(echo x | cat)", why: "pipelines are not allowed"},
	{n: "cmdsubst_no_eval_inner", f: {allowCommandSubstitution: true}, s: "echo $(eval echo x)", why: "shell evaluation is not allowed"},
	{n: "heredoc_no_redir", f: {allowHeredocs: true}, s: "cat <<EOF >out\nx\nEOF", why: "output redirections are not allowed"},
	{n: "func_block_no_subshell_needed", f: {allowFunctions: true}, s: "f() { echo x; }", why: ""},
]

shellCrossFlagTests: [for c in shellCrossFlagDenials {
	name: "shell_cross_\(c.n)"
	policy: permissions: exec: {
		features: c.f
		patterns: [["(?s).*", "allow"]]
	}
	call: {op: "authorize", tool: "exec", resource: c.s}
	expect: {
		if c.why != "" {
			kind:      "deny"
			rule:      "<invalid shell script>"
			detailHas: c.why
		}
		if c.why == "" {
			kind: "allow"
		}
	}
}]

// --- adversarial: obfuscated evaluation and hidden commands -----------------

shellEvalBypassScripts: [
	"'eval' echo x",
	"\"eval\" echo x",
	"ev'al' echo x",
	"ev\"al\" echo x",
	"command eval echo x",
	"command -- eval echo x",
	"command -p eval echo x",
	"builtin eval echo x",
	"'source' file.sh",
	"source\"\" file.sh",
	"'exec' echo x",
	"'.' file.sh",
]

shellEvalBypassTests: [for s in shellEvalBypassScripts {
	name: "shell_eval_obfuscation_\(s)"
	policy: permissions: exec: {
		features: allowEvaluation: false
		patterns: [["(?s).*", "allow"]]
	}
	call:   {op: "authorize", tool: "exec", resource: s}
	expect: {kind: "deny", rule: "<invalid shell script>", detailHas: "shell evaluation is not allowed"}
}]

// Inner commands hidden inside substitutions or compound shells must be
// authorized on their own, not ride on an allow rule matching the outer text.
shellSmuggleCases: [
	{n: "cmdsubst_unanchored", f: {allowCommandSubstitution: true}, allow: "^echo ", s: "echo $(touch marker)"},
	{n: "backtick_unanchored", f: {allowCommandSubstitution: true}, allow: "^echo ", s: "echo `touch marker`"},
	{n: "procsup_unanchored", f: {allowProcessSubstitution: true}, allow: "^cat ", s: "cat <(touch marker)"},
	{n: "procsup_out_unanchored", f: {allowProcessSubstitution: true}, allow: "^tee ", s: "tee >(touch marker)"},
	{n: "subshell_second_cmd", f: {allowSubshells: true, allowSequences: true}, allow: "^\\(echo", s: "(echo ok; touch marker)"},
	{n: "group_second_cmd", f: {allowSubshells: true, allowSequences: true}, allow: "^\\{ echo", s: "{ echo ok; touch marker; }"},
	{n: "if_body_cmd", f: {allowControlFlow: true}, allow: "^if ", s: "if true; then touch marker; fi"},
	{n: "if_cond_cmd", f: {allowControlFlow: true}, allow: "^if echo", s: "if echo ok; then touch marker; fi"},
	{n: "while_body_cmd", f: {allowControlFlow: true}, allow: "^while ", s: "while false; do touch marker; done"},
	{n: "for_body_cmd", f: {allowControlFlow: true}, allow: "^for ", s: "for x in a; do touch marker; done"},
	{n: "case_body_cmd", f: {allowControlFlow: true}, allow: "^case ", s: "case x in x) touch marker;; esac"},
	{n: "func_body_cmd", f: {allowFunctions: true}, allow: "^f\\(\\)", s: "f() { touch marker; }"},
	{n: "cmdsubst_allow_rule_covers_outer_only", f: {allowCommandSubstitution: true}, allow: "^echo ", s: "echo $(date)"},
	{n: "inner_cmd_with_assignment_prefix", f: {allowCommandSubstitution: true}, allow: "^echo ", s: "echo $(FOO=1 touch marker)"},
]

shellSmuggleTests: [for c in shellSmuggleCases {
	name: "shell_smuggle_\(c.n)"
	policy: permissions: exec: {
		features: c.f
		patterns: [[c.allow, "allow"]]
	}
	call:   {op: "authorize", tool: "exec", resource: c.s}
	expect: {kind: "deny", rule: "<unmatched>"}
}]

shellSmuggleEvalTests: [for s in ["echo $(source f.sh)", "echo $(eval echo x)"] {
	name: "shell_smuggle_inner_eval_\(s)"
	policy: permissions: exec: {
		features: allowCommandSubstitution: true
		patterns: [["(?s).*", "allow"]]
	}
	call:   {op: "authorize", tool: "exec", resource: s}
	expect: {kind: "deny", rule: "<invalid shell script>"}
}]

// Benign constructs that must NOT trip unrelated feature gates.
shellBenignAllowedTests: [for s in [
	"echo x",
	"git status",
	"printf '%s' hello",
	"! echo x",
	"time echo x",
	"# a comment mentioning eval and rm -rf is just text",
	"echo 'a | b && c'",
	"echo \"literal $ not expanded?\"", // $ not followed by name stays literal
	"VAR=value env",
	"echo ~",
] {
	name: "shell_benign_\(s)"
	policy: permissions: exec: patterns: [["(?s).*", "allow"]]
	call:   {op: "authorize", tool: "exec", resource: s}
	expect: kind: "allow"
}]

// Invalid shell syntax and degenerate scripts.
shellInvalidTests: [for s in ["echo &&", "| echo x", "if true; then echo x", "echo 'unclosed", "(( broken"] {
	name: "shell_invalid_\(s)"
	policy: permissions: exec: patterns: [["(?s).*", "allow"]]
	call:   {op: "authorize", tool: "exec", resource: s}
	expect: {kind: "deny", rule: "<invalid shell script>", detailHas: "invalid shell script"}
}]

// --- feature-only policies (no exec patterns) -------------------------------

shellFeatureOnlyTests: [for f in [
	{n: "pipe_disabled", f: {allowPipelines: false}, s: "echo a | cat", ok: false},
	{n: "pipe_enabled", f: {allowPipelines: true}, s: "echo a | cat", ok: true},
	{n: "seq_disabled", f: {allowSequences: false}, s: "echo a; echo b", ok: false},
	{n: "seq_enabled", f: {allowSequences: true}, s: "echo a; echo b", ok: true},
	{n: "redirect_disabled", f: {allowPipelines: true}, s: "echo a >f", ok: false},
	{n: "plain_ok", f: {}, s: "go build ./...", ok: true},
	{n: "other_tool_untouched", f: {}, s: "fs_read", ok: true},
] {
	name: "shell_feature_only_\(f.n)"
	policy: permissions: exec: features: f.f
	call:   {op: "authorize", tool: "exec", resource: f.s}
	expect: {
		if f.ok {
			kind: "allow"
			rule: ""
		}
		if !f.ok {
			kind: "deny"
			rule: "<invalid shell script>"
		}
	}
}]

// --- pattern effects and precedence for exec --------------------------------

shellEffectCases: [
	{n: "explicit_allow", pats: [["^echo ", "allow"]], s: "echo hi", k: "allow", rule: "^echo "},
	{n: "deny_alias_is_strict", pats: [["^echo", "deny"]], s: "echo hi", k: "deny", rule: "^echo"},
	{n: "deny_strict", pats: [["^echo", "deny-strict"]], s: "echo hi", k: "deny", rule: "^echo"},
	{n: "deny_filter_kind", pats: [["^echo", "deny-filter"]], s: "echo hi", k: "filter", rule: "^echo"},
	{n: "unmatched_default_deny", pats: [["^git ", "allow"]], s: "echo hi", k: "deny", rule: "<unmatched>"},
	{n: "unanchored_regex_partial_match", pats: [["git status", "allow"]], s: "git status --short", k: "allow", rule: "git status"},
	{n: "regex_dot_matches_any_char_not_newline", pats: [["^echo .$", "allow"]], s: "echo hi", k: "deny", rule: "<unmatched>"},
	{n: "strict_deny_beats_earlier_allow", pats: [["^echo", "allow"], ["^echo hi$", "deny-strict"]], s: "echo hi", k: "deny", rule: "^echo hi$"},
	{n: "strict_deny_beats_later_allow", pats: [["^echo hi$", "deny-strict"], ["^echo", "allow"]], s: "echo hi", k: "deny", rule: "^echo hi$"},
	{n: "strict_deny_beats_later_filter", pats: [["^echo", "deny-strict"], ["^echo hi$", "deny-filter"]], s: "echo hi", k: "deny", rule: "^echo"},
	{n: "filter_beats_earlier_allow", pats: [["^echo", "allow"], ["^echo hi$", "deny-filter"]], s: "echo hi", k: "filter", rule: "^echo hi$"},
	{n: "later_allow_overrides_earlier_filter", pats: [["^echo", "deny-filter"], ["^echo hi$", "allow"]], s: "echo hi", k: "allow", rule: "^echo hi$"},
	{n: "broad_allow_matches_substring_so_anchor_matters", pats: [["^git status$", "allow"]], s: "git status --porcelain", k: "deny", rule: "<unmatched>"},
	{n: "newline_anchor_bypass_check", pats: [["^echo$", "allow"]], s: "echo\n", k: "allow", rule: "^echo$"},
]

shellEffectTests: [for c in shellEffectCases {
	name: "shell_eff_\(c.n)"
	policy: permissions: exec: patterns: c.pats
	call:   {op: "authorize", tool: "exec", resource: c.s}
	expect: {kind: c.k, rule: c.rule}
}]

// Wildcard and selector interplay on exec (regexes on "*", exec more specific).
shellSelectorTests: [
	{
		name: "exec_only_governed_fs_rules_do_not_restrict_exec"
		policy: permissions: fs_read: patterns: [["**", "deny"]]
		call:   {op: "authorize", tool: "exec", resource: "anything"}
		expect: kind: "allow"
	}, {
		name: "star_regex_allow_covers_exec"
		policy: permissions: "*": patterns: [["^echo ", "allow"]]
		call:   {op: "authorize", tool: "exec", resource: "echo hi"}
		expect: {kind: "allow", rule: "^echo "}
	}, {
		name: "star_glob_like_pattern_is_regex_for_exec"
		policy: permissions: "*": patterns: [["^echo.*", "allow"]]
		call:   {op: "authorize", tool: "exec", resource: "echo abc"}
		expect: {kind: "allow", rule: "^echo.*"}
	}, {
		name: "exec_selector_overrides_star_non_strict"
		policy: permissions: {
			"*":   patterns: [["^echo", "deny-filter"]]
			exec: patterns: [["^echo hi$", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo hi"}
		expect: {kind: "allow", rule: "^echo hi$"}
	}, {
		name: "star_strict_deny_still_blocks_exec_allow"
		policy: permissions: {
			"*":   patterns: [["touch", "deny-strict"]]
			exec: {
				features: allowSequences: true
				patterns: [["(?s).*", "allow"]]
			}
		}
		call:   {op: "authorize", tool: "exec", resource: "echo hi; touch x"}
		expect: {kind: "deny", rule: "touch"}
	}, {
		name: "exec_features_block_even_when_only_fs_patterns_exist"
		policy: permissions: {
			exec: features: allowPipelines: false
			fs_read: patterns: [["**", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo a | cat"}
		expect: {kind: "deny", rule: "<invalid shell script>"}
	}, {
		name: "exec_features_block_even_when_star_patterns_exist"
		policy: permissions: {
			exec: features: allowCommandSubstitution: false
			"*": patterns: [[".*", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo $(date)"}
		expect: {kind: "deny", rule: "<invalid shell script>"}
	},
]

// --- multi-command decomposition and ordering -------------------------------

shellDecompositionTests: [
	{
		name: "all_pipeline_segments_allowed"
		policy: permissions: exec: {
			features: allowPipelines: true
			patterns: [["^echo ", "allow"], ["^cat$", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo hi | cat"}
		expect: kind: "allow"
	}, {
		name: "last_segment_denied_fails_whole_script"
		policy: permissions: exec: {
			features: allowPipelines: true
			patterns: [["^echo ", "allow"]]
		}
		call: {op: "authorize", tool: "exec", resource: "echo hi | touch marker"}
		expect: {kind: "deny", rule: "<unmatched>", detailHas: "in script:"}
	}, {
		name: "middle_segment_strict_denied"
		policy: permissions: exec: {
			features: allowAndOr: true
			patterns: [["(?s).*", "allow"], ["touch", "deny-strict"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo a && touch b && echo c"}
		expect: {kind: "deny", rule: "touch", detailHas: "command \"touch b\" in script:"}
	}, {
		name: "second_sequence_stmt_checked"
		policy: permissions: exec: {
			features: allowSequences: true
			patterns: [["^echo ", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo one; touch marker"}
		expect: {kind: "deny", rule: "<unmatched>"}
	}, {
		name: "filter_segment_turns_composed_verdict_filter"
		policy: permissions: exec: {
			features: allowPipelines: true
			patterns: [["(?s).*", "allow"], ["^cat$", "deny-filter"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "echo hi | cat"}
		expect: {kind: "filter", rule: "^cat$"}
	}, {
		name: "pipeline_all_and_op_split"
		policy: permissions: exec: {
			features: {allowPipelines: true, allowAndOr: true}
			patterns: [["^git status$", "allow"], ["^cat$", "allow"], ["^echo ", "allow"]]
		}
		call:   {op: "authorize", tool: "exec", resource: "git status | cat && echo done"}
		expect: kind: "allow"
	},
]

// --- exec through CheckToolCall (batch requests with script field) ----------

shellBatchTests: [
	{
		name: "exec_batch_single_allowed_script"
		policy: permissions: exec: patterns: [["^echo ", "allow"]]
		call:   {op: "checkToolCall", tool: "exec", resources: ["echo one"]}
		expect: {kind: "allow", keptCount: 1, deniedCount: 0}
	}, {
		name: "exec_batch_filter_keeps_allowed_scripts"
		policy: permissions: exec: patterns: [["^echo ", "allow"], ["^touch", "deny-filter"]]
		call:   {op: "checkToolCall", tool: "exec", resources: ["echo one", "touch a", "echo two", "touch b"]}
		expect: {kind: "allow", keptCount: 2, deniedCount: 2}
	}, {
		name: "exec_batch_strict_denial_rejects_whole_batch"
		policy: permissions: exec: patterns: [["^echo ", "allow"], ["^touch", "deny-strict"]]
		call: {op: "checkToolCall", tool: "exec", resources: ["echo one", "touch a", "echo two"]}
		expect: {
			kind:      "deny"
			scope:     "permission"
			rule:      "^touch"
			noticeHas: "the entire batch was rejected before execution"
		}
	}, {
		name: "exec_batch_filter_all_denies_nothing_to_keep"
		policy: permissions: exec: patterns: [["^touch", "deny-filter"]]
		call:   {op: "checkToolCall", tool: "exec", resources: ["touch a", "touch b"]}
		expect: {kind: "allow", keptCount: 0, deniedCount: 2}
	}, {
		name: "exec_batch_disabled_feature_is_strict_deny"
		policy: permissions: exec: {
			features: allowPipelines: false
			patterns: [["(?s).*", "allow"]]
		}
		call: {op: "checkToolCall", tool: "exec", resources: ["echo ok", "echo a | cat"]}
		expect: {
			kind:      "deny"
			scope:     "permission"
			rule:      "<invalid shell script>"
			noticeHas: "the entire batch was rejected before execution"
		}
	}, {
		name: "exec_batch_not_list_malformed"
		policy: permissions: exec: patterns: [["(?s).*", "allow"]]
		call:   {op: "checkToolCall", tool: "exec", argsKind: "notList"}
		expect: {kind: "deny", scope: "permission", rule: "<malformed arguments>", detailHas: "requests"}
	}, {
		name: "exec_batch_bad_item_malformed"
		policy: permissions: exec: patterns: [["(?s).*", "allow"]]
		call:   {op: "checkToolCall", tool: "exec", resources: ["echo ok"], argsKind: "badItem"}
		expect: {kind: "deny", scope: "permission", rule: "<malformed arguments>", detailHas: "requests[0]"}
	}, {
		name: "exec_batch_max_batch_size_beats_permissions"
		policy: {
			limits: tools: maxBatchSize: 1
			permissions: exec: patterns: [["^touch", "deny-strict"], ["(?s).*", "allow"]]
		}
		call:   {op: "checkToolCall", tool: "exec", resources: ["touch a", "echo b"]}
		expect: {kind: "deny", scope: "tools", limit: "maxBatchSize"}
	},
]

// --- combinations: shell features x regex patterns --------------------------
// Feature gates run before pattern checks. When a feature is enabled, its
// commands/redirects still have to satisfy the regex patterns.

shellComboCases: [
	{
		n:   "redir_enabled_but_target_pattern_not_matched",
		f:   {allowOutputRedirects: true}
		pats: [["^cat$", "allow"]]
		s:   "cat > secret.txt"
		k:   "deny"
		rule: "<unmatched>"
	},
	{
		n:   "redir_enabled_and_redirect_visible_to_deny_rule",
		f:   {allowOutputRedirects: true}
		pats: [["(?s).*", "allow"], ["secret\\.txt", "deny-strict"]]
		s:   "cat > secret.txt"
		k:   "deny"
		rule: "secret\\.txt"
	},
	{
		n:   "redir_enabled_and_statement_matches_explicit_pattern",
		f:   {allowOutputRedirects: true}
		pats: [["^cat >out\\.txt$", "allow"]]
		s:   "cat > out.txt"
		k:   "allow"
		rule: "^cat >out\\.txt$"
	},
	{
		n:   "redir_disabled_even_though_pattern_would_allow_redirect",
		f:   {allowOutputRedirects: false}
		pats: [["(?s).*", "allow"], ["cat", "allow"]]
		s:   "cat > out.txt"
		k:   "deny"
		rule: "<invalid shell script>"
	},
	{
		n:   "input_redir_enabled_pattern_hides_input_path",
		f:   {allowInputRedirects: true}
		pats: [["^cat <in\\.txt$", "allow"]]
		s:   "cat <in.txt"
		k:   "allow"
		rule: "^cat <in\\.txt$"
	},
	{
		n:   "pipe_feature_on_pattern_allows_only_first_stage",
		f:   {allowPipelines: true}
		pats: [["^echo ", "allow"]]
		s:   "echo ok | touch marker"
		k:   "deny"
		rule: "<unmatched>"
	},
	{
		n:   "pipe_feature_off_strict_deny_pattern_never_reached",
		f:   {allowPipelines: false}
		pats: [["(?s).*", "allow"], ["touch", "deny-strict"]]
		s:   "echo ok | touch marker"
		k:   "deny"
		rule: "<invalid shell script>"
	},
	{
		n:   "cmdsubst_enabled_inner_redirect_hits_strict_pattern",
		f:   {allowCommandSubstitution: true, allowOutputRedirects: true}
		pats: [["(?s).*", "allow"], ["secret", "deny-strict"]]
		s:   "echo $(cat secret)"
		k:   "deny"
		rule: "secret"
	},
	{
		n:   "cmdsubst_enabled_inner_pipe_blocked_by_pipe_feature",
		f:   {allowCommandSubstitution: true, allowPipelines: false}
		pats: [["(?s).*", "allow"]]
		s:   "echo $(echo a | cat)"
		k:   "deny"
		rule: "<invalid shell script>"
	},
	{
		n:   "cmdsubst_and_pipe_enabled_outer_allow_not_enough_for_inner_pipe_stage",
		f:   {allowCommandSubstitution: true, allowPipelines: true}
		pats: [["^echo ", "allow"]]
		s:   "echo $(echo a | cat)"
		k:   "deny"
		rule: "<unmatched>"
	},
	{
		n:   "heredoc_enabled_body_is_data_not_separate_commands",
		f:   {allowHeredocs: true}
		pats: [["(?s)^cat <<EOF", "allow"], ["^touch", "deny-strict"]]
		s:    "cat <<EOF\ntouch data line\nEOF"
		k:    "allow"
		rule: "(?s)^cat <<EOF"
	},
	{
		n:    "heredoc_enabled_unexpanded_substitution_text_not_executed",
		f:    {allowHeredocs: true}
		pats: [["(?s)^cat", "allow"]]
		s:    "cat <<'EOF'\n$(touch marker)\nEOF"
		k:    "allow"
		rule: "(?s)^cat"
	},
	{
		n:   "heredoc_enabled_expanding_body_cmdsubst_still_feature_gated",
		f:   {allowHeredocs: true, allowCommandSubstitution: false}
		pats: [["(?s).*", "allow"]]
		s:   "cat <<EOF\n$(date)\nEOF"
		k:   "deny"
		rule: "<invalid shell script>"
	},
	{
		n:   "heredoc_and_cmdsubst_both_enabled_inner_cmd_authorized",
		f:   {allowHeredocs: true, allowCommandSubstitution: true}
		pats: [["(?s)^cat", "allow"], ["^date$", "allow"]]
		s:   "cat <<EOF\n$(date)\nEOF"
		k:   "allow"
		rule: "^date$"
	},
	{
		n:   "allow_evaluation_with_anchored_regex_pattern_still_requires_match",
		f:   {allowEvaluation: true}
		pats: [["^eval echo ok$", "allow"]]
		s:   "eval echo nope"
		k:   "deny"
		rule: "<unmatched>"
	},
	{
		n:   "subshell_enabled_allow_on_group_regex_does_not_hide_strict_deny_inner",
		f:   {allowSubshells: true, allowSequences: true}
		pats: [["(?s)^\\(.*\\)$", "allow"], ["touch", "deny-strict"]]
		s:   "(echo ok; touch marker)"
		k:   "deny"
		rule: "touch"
	},
]

shellComboTests: [for row in shellComboCases {
	c: row & {rule: string | *""}
	name: "shell_combo_\(c.n)"
	policy: permissions: exec: {
		features: c.f
		patterns: c.pats
	}
	call: {op: "authorize", tool: "exec", resource: c.s}
	expect: {kind: c.k, rule: c.rule}
}]

shellTests: [for group in [
	shellFeatureSweepTests,
	shellUmbrellaRedirTests,
	shellCrossFlagTests,
	shellEvalBypassTests,
	shellSmuggleTests,
	shellSmuggleEvalTests,
	shellBenignAllowedTests,
	shellInvalidTests,
	shellFeatureOnlyTests,
	shellEffectTests,
	shellSelectorTests,
	shellDecompositionTests,
	shellComboTests,
	shellBatchTests,
] for tc in group {tc}]
