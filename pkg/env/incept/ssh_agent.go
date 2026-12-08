package incept

import (
	"context"
	"os"
	"os/exec"
	"strings"

	gitsession "github.com/dagger/dagger/engine/session/git"
)

// EnsureSSHAgent prepares SSH authentication using Dagger's own lazy,
// per-remote identity discovery. The socket must be in the environment before
// the engine and nested SDK sessions are created.
func EnsureSSHAgent(ctx context.Context, remote string) (func() error, error) {
	if os.Getenv("SSH_AUTH_SOCK") != "" {
		return func() error { return nil }, nil
	}
	auth := gitsession.NewGitAttachable(ctx)
	resp, err := auth.PreparePushSSHAuth(ctx, &gitsession.PreparePushSSHAuthRequest{Remote: remote})
	if err != nil {
		_ = auth.Close()
		return nil, err
	}
	if err := os.Setenv("SSH_AUTH_SOCK", resp.SocketPath); err != nil {
		_ = auth.Close()
		return nil, err
	}
	return auth.Close, nil
}

// sshSourceRemote finds an SSH --src before incept starts either Dagger
// session. @ref is resolved with the same origin lookup as agent chat.
func sshSourceRemote(args []string) string {
	for i, arg := range args {
		var src string
		switch {
		case arg == "--src" && i+1 < len(args):
			src = args[i+1]
		case strings.HasPrefix(arg, "--src="):
			src = strings.TrimPrefix(arg, "--src=")
		default:
			continue
		}
		if strings.HasPrefix(src, "@") {
			out, err := exec.Command("git", "remote", "get-url", "origin").Output()
			if err != nil {
				return ""
			}
			src = strings.TrimSpace(string(out))
		}
		src, _, _ = strings.Cut(src, "#")
		if strings.HasPrefix(src, "git@") || strings.HasPrefix(src, "ssh://") {
			return src
		}
	}
	return ""
}
