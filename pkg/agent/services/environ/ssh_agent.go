package environ

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// sshAgent is a throwaway agent backing an SSH environ create when the host
// has no SSH_AUTH_SOCK. It mirrors Dagger's own pushSSHAgent pattern
// (.extern/dagger engine/session/git/git_push_ssh.go): start
// `ssh-agent -D -a sock` on the host, then ssh-add the IdentityFiles ssh -G
// resolves for the remote host. Dagger remote-git reads accept only an
// SSHAuthSocket, never a raw key file, so the agent is the only fallback.
type sshAgent struct {
	dir, socket string
	cmd         *exec.Cmd
	done        chan struct{}
}

// startSSHAgentFor returns an SSH auth socket usable for cloning repo.
// When SSH_AUTH_SOCK is already set it is returned unchanged and the result
// agent is nil (the user's agent is never touched, loaded into, or stopped).
// Otherwise a temporary agent is started and the configured identities are
// added. Call close on the returned agent after the clone finishes.
func startSSHAgentFor(ctx context.Context, repo string) (*sshAgent, string, error) {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		return nil, sock, nil
	}

	host, err := sshHostFor(repo)
	if err != nil {
		return nil, "", err
	}
	keys, err := sshIdentitiesFor(ctx, host)
	if err != nil {
		return nil, "", err
	}
	if len(keys) == 0 {
		return nil, "", fmt.Errorf("no SSH identity files for %q; set SSH_AUTH_SOCK or configure an IdentityFile in ~/.ssh/config", host)
	}

	dir, err := os.MkdirTemp("", "veg-ssh-")
	if err != nil {
		return nil, "", err
	}
	a := &sshAgent{dir: dir, socket: filepath.Join(dir, "agent.sock"), done: make(chan struct{})}
	a.cmd = exec.CommandContext(ctx, "ssh-agent", "-D", "-a", a.socket)
	if err := a.cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, "", fmt.Errorf("start ssh-agent (OpenSSH required): %w", err)
	}
	go func() {
		_ = a.cmd.Wait()
		close(a.done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(a.socket); err == nil {
			break
		}
		select {
		case <-a.done:
			_ = os.RemoveAll(dir)
			return nil, "", fmt.Errorf("ssh-agent exited before becoming ready")
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			a.close()
			return nil, "", fmt.Errorf("wait for ssh-agent: timed out")
		}
	}

	for _, key := range keys {
		// Unencrypted keys only: the TUI cannot run an askpass helper, so a
		// passphrase-protected key must already live in the user's agent.
		cmd := exec.Command("ssh-add", key)
		cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+a.socket, "SSH_ASKPASS_REQUIRE=never")
		cmd.Stdin = nil
		if out, err := cmd.CombinedOutput(); err != nil {
			a.close()
			return nil, "", fmt.Errorf("ssh-add %s: %w: %s (passphrase-protected keys must be loaded into SSH_AUTH_SOCK)", key, err, strings.TrimSpace(string(out)))
		}
	}
	return a, a.socket, nil
}

// close stops the agent and removes its socket directory. Safe on nil.
func (a *sshAgent) close() {
	if a == nil {
		return
	}
	if a.cmd.Process != nil {
		_ = a.cmd.Process.Kill()
	}
	<-a.done // reap before removing the socket directory
	_ = os.RemoveAll(a.dir)
}

// sshHostFor extracts the SSH host from a scp-style remote, git@host:org/repo.
func sshHostFor(repo string) (string, error) {
	host := strings.TrimPrefix(repo, "git@")
	if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i]
	}
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, "\r\n\x00") {
		return "", fmt.Errorf("invalid SSH host in source %q", repo)
	}
	return host, nil
}

// sshIdentitiesFor asks `ssh -G` which IdentityFiles apply to host, using
// the user's own ssh config. Same discovery Dagger uses for push auth.
func sshIdentitiesFor(ctx context.Context, host string) ([]string, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ssh", "-G", "-o", "CanonicalizeHostname=no", "--", host).Output()
	if err != nil {
		return nil, fmt.Errorf("ssh -G %s: %w", host, err)
	}
	var keys []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[0] == "identityfile" {
			if p, err := filepath.EvalSymlinks(expandHome(f[1])); err == nil {
				keys = append(keys, p)
			}
		}
	}
	return keys, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
