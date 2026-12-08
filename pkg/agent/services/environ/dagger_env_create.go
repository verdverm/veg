package environ

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"cuelang.org/go/cue"
	dagger "dagger.io/dagger/core"
	"github.com/google/uuid"
	"github.com/verdverm/veg/pkg/config"
	"github.com/verdverm/veg/pkg/env/dag"
)

func (le *localEnviron) git(repo string) (*dagger.GitRepository, error) {
	_, sock, err := startSSHAgentFor(le.ctx, repo)
	if err != nil {
		return nil, err
	}
	opts := dagger.GitOpts{
		SSHAuthSocket: le.dag.Host().UnixSocket(sock),
	}
	if home, err := os.UserHomeDir(); err == nil {
		if knownHosts, err := os.ReadFile(home + "/.ssh/known_hosts"); err == nil {
			opts.SSHKnownHosts = string(knownHosts)
		}
	}
	return le.dag.Git(repo, opts), nil
}

// Create from dir, FROM (containers and EIDs)
// ... but how do we do both

type EnvironCreateOptions struct {
	Name string `json:"name"`

	// where to get a filesystem
	SrcUri  string `json:"srcUri"`
	SrcPath string `json:"srcPath"`

	// where to put the filesystem
	FromUri string `json:"fromUri"` // if not set, FROM SCRATCH
	DstPath string `json:"dstPath"` // where src is attached in FromUri
	Workdir string `json:"workdir"` // the workdir, defaults to DstPath or FromUri's value if not set

	EnvValue cue.Value `jaon:"-"`

	// Env map[string]string
}

// let's make this clearer
// 1. srcUri is files (typically from the outside via a ref, extract just the files from a oci://...)
// 2. fromUri is containers (outside and everything inside)
func (le *localEnviron) Create(opts *EnvironCreateOptions) (envUri string, err error) {
	// fmt.Printf("fs.Create.input: %#+v\n", pretty.Formatter(opts))

	// setup container for consistency, `FROM scratch` if not set
	c := le.dag.Container().WithEnvVariable("BUSTED_CACHE", time.Now().Local().String())

	// do we have an environment to attach?
	if opts.EnvValue.Exists() {
		d, _ := dag.NewClient(le.ctx, le.dag)

		kval := opts.EnvValue.LookupPath(cue.ParsePath("$kind"))
		if !kval.Exists() {
			return "", fmt.Errorf("in agent environ %q: expected veg/env.#Container(Like), missing kind", opts.Name)
		}
		kind, err := kval.String()
		if err != nil {
			return "", fmt.Errorf("in agent environ %q: %w", opts.Name, err)
		}
		switch kind {
		case "#container", "#dockerBuild", "#hostImage":
			val, err := d.Container(opts.EnvValue, false)
			if err != nil {
				return "", err
			}
			val, err = val.Sync(le.ctx)
			if err != nil {
				return "", err
			}
			c = val
		default:
			return "", fmt.Errorf("in agent environ %q: unsupported container kind %q", opts.Name, kind)
		}
	} else if opts.FromUri != "" {
		furi, err := url.Parse(opts.FromUri)
		if err != nil {
			// fmt.Println("error:", err)
		} else {
			// fmt.Println("  furi:", furi.Scheme, furi.Host, furi.Path, furi.Query())
		}

		switch furi.Scheme {
		case "veg", "oci":
			// need to strip oci:// and any query params
			// then use the query params
			from := fmt.Sprintf("%s%s", furi.Host, furi.Path)

			// dagger/buildkit doesn't like docker.io in the FROM value?
			from = strings.TrimPrefix(from, "docker.io/")
			// fmt.Println("from:", from)

			// FROM that image
			c, err = c.From(daggerRef(from), dagger.ContainerFromOpts{NoLock: true}).Sync(le.ctx)
			if err != nil {
				return "", fmt.Errorf("while fetching source image: %w", err)
			}

		//
		// room for more sandboxes and generalization
		//

		default:
			if err != nil {
				return "", fmt.Errorf("unsupported from scheme: %q", furi.Scheme)
			}

		}

		// set the workdir if provided
		if opts.Workdir != "" {
			// HMMM, let's try ignoring this for now
			// 1. we want to use the container default if possible
			// 2. this seems to always be set, based on the host workdir, not the one we want *in* the container
			// c = c.WithWorkdir(opts.Workdir)
		}
	}

	// do we have a source filesystem to attach?
	if opts.SrcUri != "" {
		var d *dagger.Directory
		var sshAgents []*sshAgent
		defer func() {
			for _, a := range sshAgents {
				a.close()
			}
		}()
		// ensure an SSH agent socket exists for the whole Create: the git
		// fetch is lazy and runs during persistEnviron, so a per-clone
		// lifetime is too short and the socket would be dead by then.
		ensureAgent := func(repo string) error {
			agent, _, err := startSSHAgentFor(le.ctx, repo)
			if err != nil {
				return err
			}
			if agent != nil {
				sshAgents = append(sshAgents, agent)
			}
			return nil
		}

		repo, ref, hasRef := strings.Cut(opts.SrcUri, "#")
		if strings.HasPrefix(repo, "git@") {
			if err := ensureAgent(repo); err != nil {
				return "", err
			}
			r, err := le.git(repo)
			if err != nil {
				return "", err
			}
			if hasRef {
				d = r.Ref(ref).Tree()
			} else {
				d = r.Head().Tree()
			}
		} else {
			suri, err := url.Parse(opts.SrcUri)
			if err != nil {
				return "", fmt.Errorf("invalid source URI %q: %w", opts.SrcUri, err)
			}

			switch suri.Scheme {
			case "git", "http", "https":
				r := le.dag.Git(strings.TrimSuffix(opts.SrcUri, "#"+suri.Fragment))
				if suri.Fragment == "" {
					d = r.Head().Tree()
				} else {
					d = r.Ref(suri.Fragment).Tree()
				}

			case "ssh":
				sshRepo := "git@" + suri.Host + ":" + strings.TrimPrefix(suri.Path, "/")
				if err := ensureAgent(sshRepo); err != nil {
					return "", err
				}
				r, err := le.git(sshRepo)
				if err != nil {
					return "", err
				}
				if suri.Fragment == "" {
					d = r.Head().Tree()
				} else {
					d = r.Ref(suri.Fragment).Tree()
				}

			case "file":
				d = le.dag.Host().Directory(suri.Path, dagger.HostDirectoryOpts{
					Include:   []string{"*", "dagger.lock"},
					Gitignore: true,
					NoCache:   true,
				})

			// this should probably be oci only?
			case "veg", "oci":
				// do we need to trim prefixes, we really need to get consistent about them (probobly keep, not trim, when persisting to db or state)
				_, env, err := le.LookupEnviron(opts.SrcUri)
				if err != nil {
					return "", fmt.Errorf("while looking up environment(%s): %w", envUri, err)
				}

				// todo, this should be parameterized
				d = env.Directory(".")
				if err != nil {
					return "", fmt.Errorf("while fetching source image: %w", err)
				}
				// fmt.Println("filsys from:", opts.SrcUri)

			default:
				return "", fmt.Errorf("unsupported source scheme: %q", suri.Scheme)
			}
		}

		// get subpath within source filesystem
		if opts.SrcPath != "" {
			d = d.Directory(opts.SrcPath)
		}

		// attach point for incoming source, "" will use env default
		c = c.WithDirectory(opts.DstPath, d)
		if strings.HasPrefix(opts.SrcUri, "git@") || strings.HasPrefix(opts.SrcUri, "ssh://") {
			repo, _, _ := strings.Cut(opts.SrcUri, "#")
			if suri, err := url.Parse(repo); err == nil && strings.HasPrefix(repo, "ssh://") {
				repo = "git@" + suri.Host + ":" + strings.TrimPrefix(suri.Path, "/")
			}
			workdir := opts.DstPath
			if opts.Workdir != "" {
				workdir = opts.Workdir
			}
			c = c.WithWorkdir(workdir).
				WithExec([]string{"git", "init"}).
				WithExec([]string{"git", "remote", "remove", "origin"}, dagger.ContainerWithExecOpts{Expect: dagger.ReturnTypeAny}).
				WithExec([]string{"git", "remote", "add", "origin", repo})
		}

		// opts.DstPath = dp
		if opts.Workdir != "" {
			c = c.WithWorkdir(opts.Workdir)
		}

	}

	// fmt.Printf("sf.createSession.opts.final: %#+v\n", pretty.Formatter(opts))
	name := opts.Name
	if name == "" {
		name = opts.SrcUri
	}
	if name == "" {
		name = opts.FromUri
	}

	// create a new uri
	envUri = fmt.Sprintf("%s/%s:%s", config.Veg.RegistryHost, uuid.New().String(), "0")
	tEnv := &Environ{
		Name:    name,
		SrcUri:  opts.SrcUri,
		SrcPath: opts.SrcPath,
		FromUri: opts.FromUri,
		DstPath: opts.DstPath,
	}

	// persist
	// fmt.Println("saving as:", envUri)
	err = le.persistEnviron(envUri, tEnv, c)
	// fmt.Println("saved:", envUri, err)

	return envUri, err
}
