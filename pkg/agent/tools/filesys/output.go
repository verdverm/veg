package filesys

import (
	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/policy"
)

func boundedOutput(ctx agent.Context, pol *policy.Policy, tool, output string) (string, bool, string) {
	limited := pol.LimitItemOutput(ctx, tool, output)
	return limited.Content, limited.Notice != "", limited.Notice
}
