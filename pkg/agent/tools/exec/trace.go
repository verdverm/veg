package exec

import (
	"github.com/verdverm/veg/pkg/agent/policy"
)

func stampBatchTrace(tr *policy.DenialTrace, index, total, priorRun int) *policy.DenialTrace {
	if tr == nil {
		tr = &policy.DenialTrace{Stage: "pattern"}
	}
	tr.BatchIndex = index
	tr.BatchSize = total
	tr.PriorScriptsRun = priorRun
	return tr
}

func deniedPaths(denied []policy.Verdict) []string {
	paths := make([]string, len(denied))
	for i, d := range denied {
		paths[i] = d.Resource
	}
	return paths
}
