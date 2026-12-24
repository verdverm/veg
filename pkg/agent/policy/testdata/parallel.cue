// Parallel tool calls in one model response (step scope).
package testdata

parallelNs: [1, 2, 4, 10]

parallelTests: [for cnt in parallelNs {
	name: "parallel_n\(cnt)"
	policy: limits: step: maxToolCalls: 2
	call: {op: "checkModelResponse", calls: cnt}
	expect: #V & {
		if cnt > 2 {
			kind:      "trim"
			scope:     "step"
			limit:     "maxToolCalls"
			keep:      2
			remaining: cnt - 2
			detailHas: "response requested \(cnt) tool calls, max is 2"
		}
	}
}]
