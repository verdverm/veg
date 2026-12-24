package environ

import (
	"context"
	"fmt"
)

// EnvVars returns the persistent environment variables configured on the
// container environment identified by envUri, formatted as "KEY=VALUE".
func (le *localEnviron) EnvVars(ctx context.Context, envUri string) ([]string, error) {
	_, container, err := le.LookupEnviron(envUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environment(%s) for env vars: %w", envUri, err)
	}
	vars, err := container.EnvVariables(ctx)
	if err != nil {
		return nil, fmt.Errorf("while listing environment(%s) variables: %w", envUri, err)
	}
	pairs := make([]string, 0, len(vars))
	for i := range vars {
		name, err := vars[i].Name(ctx)
		if err != nil {
			return nil, fmt.Errorf("while reading variable name: %w", err)
		}
		value, err := vars[i].Value(ctx)
		if err != nil {
			return nil, fmt.Errorf("while reading value for %s: %w", name, err)
		}
		pairs = append(pairs, name+"="+value)
	}
	return pairs, nil
}
