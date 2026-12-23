// CheckBatch and BatchSize: batch-size caps and selector precedence.
package testdata

// --- a single tool: batch-size cap swept over batch sizes -------------------

batchCaps: [{v: 0, n: "zero"}, {v: 1, n: "one"}, {v: -1, n: "unlimited"}]
batchNs:   [1, 2, 100]

batchTests: [for c in batchCaps for sz in batchNs {
	name: "batch_\(c.n)_n\(sz)"
	policy: limits: tools: maxBatchSize: c.v
	call: {op: "checkBatch", tool: "fs_read", n: sz}
	expect: #V & {
		if c.v >= 0 && sz > c.v {
			kind:      "deny"
			scope:     "tools"
			limit:     "maxBatchSize"
			detailHas: "fs_read received \(sz) requests, max is \(c.v)"
		}
	}
}]

// Guidance configured for a limit is appended to the notice.
batchGuidanceTests: [{
	name: "batch_guidance"
	policy: {
		limits: tools: maxBatchSize:   1
		guidance: tools: maxBatchSize: "batch fewer items"
	}
	call:   {op: "checkBatch", tool: "fs_read", n: 3}
	expect: {kind: "deny", scope: "tools", limit: "maxBatchSize", noticeHas: "batch fewer items"}
}]

// --- BatchSize: selector precedence ----------------------------------------

batchSizeTools: {
	fs_read:  2
	exec:     5
	fs_write: 5
}

batchSizeTests: [for t, want in batchSizeTools {
	name: "batchSize_\(t)"
	policy: limits: tools: {
		maxBatchSize: 100
		"*":          {maxBatchSize: 5}
		fs_read:      {maxBatchSize: 2}
	}
	call: {op: "batchSize", tool: t, n: 10}
	expect: batchSize: want
}]
