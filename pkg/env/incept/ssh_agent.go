package incept

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// sshAgent is a throwaway agent for the veg process. Dagger authenticates SSH
// git remotes through SSH_AUTH_SOCK taken from the client process environment
// (client metadata SSHAuthSocketPath), and the session's SocketProvider
// attachable — served by the incept process — dials that path on the host and
// forwards to the engine. So the agent must be started and exported into the
// environment before incept establishes the engine session.
type sshAgent struct {
	dir, socket string
	cmd         *exec.Cmd
	done        chan struct{}
}

var procSSHAgent *sshAgent

// EnsureSSHAgent guarantees SSH_AUTH_SOCK is set in this process's
// environment before the Dagger session connects. When the host already has
// an agent, it is left untouched. Otherwise a temporary agent is started and
// the standard identities are loaded; it lives until ShutdownSSHAgent.
// Idempotent: later calls are no-ops.
func EnsureSSHAgent() error {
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
	a.cmd = exec.Command("ssh-agent", "-D", "-a", a.socket)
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

	if err := a.loadDefaultIdentities(); err != nil {
		a.close()
		return err
	}

	procSSHAgent = a
	os.Setenv("SSH_AUTH_SOCK", a.socket)
	return nil
}

// loadDefaultIdentities adds the standard default id_* keys. Unencrypted
// keys only: there is no askpass in this path.
func (a *sshAgent) loadDefaultIdentities() error {
	keys := defaultIdentities()
	if len(keys) == 0 {
		return fmt.Errorf("no SSH identity files found; set SSH_AUTH_SOCK or add a key to ~/.ssh")
	}
	for _, key := range keys {
		cmd := exec.Command("ssh-add", key)
		cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+a.socket, "SSH_ASKPASS_REQUIRE=never")
		cmd.Stdin = nil
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ssh-add %s: %w: %s (passphrase-protected keys must be loaded into SSH_AUTH_SOCK before starting veg)", key, err, strings.TrimSpace(string(out)))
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
