package filesys

import (
	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/tools/limits"
)

func boundedOutput(ctx agent.Context, policy *limits.Policy, tool, output string) (string, bool, string) {
	limited := policy.LimitItemOutput(ctx, tool, output)
	return limited.Content, limited.Notice != "", limited.Notice
}
