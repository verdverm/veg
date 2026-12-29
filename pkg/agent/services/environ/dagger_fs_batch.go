package environ

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	dagger "dagger.io/dagger/core"
)

type FileWriteRequest struct {
	Path    string
	Content string
}

type FileEditRequest struct {
	Path  string
	Edits []EditOp
}

// WriteFiles applies all writes to one working container and publishes only
// the final container. An error identifies the request that aborted the batch.
func (le *localEnviron) WriteFiles(envUri string, requests []FileWriteRequest) (string, error) {
	return le.WriteFilesContext(context.Background(), envUri, requests)
}

// WriteFilesContext is WriteFiles using ctx for Dagger calls so cancellation
// and deadlines abort a stalled engine request instead of hanging forever.
func (le *localEnviron) WriteFilesContext(ctx context.Context, envUri string, requests []FileWriteRequest) (string, error) {
	if len(requests) == 0 {
		return envUri, nil
	}
	_, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return "", fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	for i, request := range requests {
		if request.Path == "" {
			return "", fmt.Errorf("write request %d: path is required", i)
		}
		_, name := filepath.Split(request.Path)
		working, err = working.WithFile(request.Path, le.dag.File(name, request.Content)).Sync(ctx)
		if err != nil {
			return "", fmt.Errorf("write request %d (%s): %w", i, request.Path, err)
		}
	}
	return le.publishBatch(envUri, working)
}

// EditFiles applies requests sequentially to one working container. Contents
// contains the final content produced by each request.
func (le *localEnviron) EditFiles(envUri string, requests []FileEditRequest) (string, []string, error) {
	return le.EditFilesContext(context.Background(), envUri, requests)
}

// EditFilesContext is EditFiles using ctx for Dagger calls so cancellation
// and deadlines abort a stalled engine request instead of hanging forever.
func (le *localEnviron) EditFilesContext(ctx context.Context, envUri string, requests []FileEditRequest) (string, []string, error) {
	if len(requests) == 0 {
		return envUri, []string{}, nil
	}
	_, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return "", nil, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	contents := make([]string, len(requests))
	for i, request := range requests {
		if request.Path == "" {
			return "", nil, fmt.Errorf("edit request %d: path is required", i)
		}
		content, err := working.File(request.Path).Contents(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("edit request %d (%s): while reading: %w", i, request.Path, err)
		}
		for _, edit := range request.Edits {
			if edit.Old == "" {
				return "", nil, fmt.Errorf("edit request %d (%s): old text must not be empty", i, request.Path)
			}
			count := edit.Count
			if count == 0 {
				count = 1
			}
			found := strings.Count(content, edit.Old)
			if found != count {
				return "", nil, fmt.Errorf("edit request %d (%s): expected %d matches, found %d", i, request.Path, count, found)
			}
			content = strings.Replace(content, edit.Old, edit.New, count)
		}
		_, name := filepath.Split(request.Path)
		working, err = working.WithFile(request.Path, le.dag.File(name, content)).Sync(ctx)
		if err != nil {
			return "", nil, fmt.Errorf("edit request %d (%s): while writing: %w", i, request.Path, err)
		}
		contents[i] = content
	}
	nextUri, err := le.publishBatch(envUri, working)
	if err != nil {
		return "", nil, err
	}
	return nextUri, contents, nil
}

// DeleteFiles stats and removes each path from the same working container,
// then publishes the final container once.
func (le *localEnviron) DeleteFiles(envUri string, paths []string) (string, error) {
	if len(paths) == 0 {
		return envUri, nil
	}
	_, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return "", fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	for i, path := range paths {
		if path == "" {
			return "", fmt.Errorf("delete request %d: path is required", i)
		}
		dir := working.Directory(".")
		exists, err := dir.Exists(le.ctx, path, dagger.DirectoryExistsOpts{})
		if err != nil {
			return "", fmt.Errorf("delete request %d (%s): while checking path: %w", i, path, err)
		}
		if !exists {
			return "", fmt.Errorf("delete request %d (%s): path not found", i, path)
		}
		isDir, err := dir.Exists(le.ctx, path, dagger.DirectoryExistsOpts{ExpectedType: dagger.ExistsTypeDirectoryType})
		if err != nil {
			return "", fmt.Errorf("delete request %d (%s): while checking type: %w", i, path, err)
		}
		if isDir {
			working = working.WithoutDirectory(path)
		} else {
			working = working.WithoutFile(path)
		}
		working, err = working.Sync(le.ctx)
		if err != nil {
			return "", fmt.Errorf("delete request %d (%s): %w", i, path, err)
		}
	}
	return le.publishBatch(envUri, working)
}

func (le *localEnviron) publishBatch(envUri string, working *dagger.Container) (string, error) {
	nextUri, _, err := IncrementTag(envUri)
	if err != nil {
		return "", fmt.Errorf("while incrementing tag(%s): %w", envUri, err)
	}
	if err := le.persistEnviron(nextUri, nil, working); err != nil {
		return "", fmt.Errorf("while persisting batch environment(%s): %w", nextUri, err)
	}
	return nextUri, nil
}
