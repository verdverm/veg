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

// sshAgent is a throwaway agent for the environ service process. The Dagger
// CLI authenticates SSH git remotes through the SSH_AUTH_SOCK in the client
// process's environment (clientMetadata SSHAuthSocketPath), so the agent must
// be started before the Dagger session connects and exported into this
// process's environment — not per-clone.
type sshAgent struct {
	dir, socket string
	cmd         *exec.Cmd
	done        chan struct{}
}

var procSSHAgent *sshAgent

// ensureProcessSSHAgent guarantees SSH_AUTH_SOCK is set in this process's
// environment before the Dagger session starts. When the host already has an
// agent, it is left untouched. Otherwise a temporary agent is started and the
// default identities are loaded; it lives until ShutdownSSHAgent.
// Idempotent: later calls are no-ops.
func ensureProcessSSHAgent(ctx context.Context) error {
	if os.Getenv("SSH_AUTH_SOCK") != "" {
		return nil // user's agent; never touch it
	}
	if procSSHAgent != nil {
		return nil
	}

	dir, err := os.MkdirTemp("", "veg-ssh-")
	if err != nil {
		return err
	}
	a := &sshAgent{dir: dir, socket: filepath.Join(dir, "agent.sock"), done: make(chan struct{})}
	a.cmd = exec.CommandContext(ctx, "ssh-agent", "-D", "-a", a.socket)
	if err := a.cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("start ssh-agent (OpenSSH required): %w", err)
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
			os.RemoveAll(dir)
			return fmt.Errorf("ssh-agent exited before becoming ready")
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			a.close()
			return fmt.Errorf("wait for ssh-agent: timed out")
		}
	}

	if err := a.loadDefaultIdentities(ctx); err != nil {
		a.close()
		return err
	}

	procSSHAgent = a
	os.Setenv("SSH_AUTH_SOCK", a.socket)
	return nil
}

// loadDefaultIdentities adds the identities ssh -G resolves for github.com —
// the overwhelmingly common remote — and falls back to the default id_* keys.
// Unencrypted keys only: there is no askpass in this path.
func (a *sshAgent) loadDefaultIdentities(ctx context.Context) error {
	keys, err := sshIdentitiesFor(ctx, "github.com")
	if err != nil || len(keys) == 0 {
		keys = defaultIdentities()
	}
	if len(keys) == 0 {
		return fmt.Errorf("no SSH identity files found; set SSH_AUTH_SOCK or configure an IdentityFile in ~/.ssh/config")
	}
	for _, key := range keys {
		cmd := exec.Command("ssh-add", key)
		cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+a.socket, "SSH_ASKPASS_REQUIRE=never")
		cmd.Stdin = nil
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ssh-add %s: %w: %s (passphrase-protected keys must be loaded into SSH_AUTH_SOCK before starting the agent)", key, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// defaultIdentities lists the standard ~/.ssh keys in ssh's default order.
func defaultIdentities() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	names := []string{"id_ed25519", "id_ecdsa", "id_ecdsa_sk", "id_rsa", "id_dsa"}
	var keys []string
	for _, n := range names {
		p := filepath.Join(home, ".ssh", n)
		if _, err := os.Stat(p); err == nil {
			keys = append(keys, p)
		}
	}
	return keys
}

// ShutdownSSHAgent stops the process agent, if we started one.
func ShutdownSSHAgent() {
	procSSHAgent.close()
	procSSHAgent = nil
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
	os.RemoveAll(a.dir)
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
