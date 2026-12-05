package environ

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	dagger "dagger.io/dagger/core"
	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/verdverm/veg/pkg/config"
)

// The registry has two addresses: config.Veg.RegistryHost is the client-side
// address used in canonical environment URIs, database records, and crane
// calls; config.Veg.RegistryDaggerHost is the address the Dagger engine
// resolves. They differ for the local setup (localhost vs
// host.docker.internal) and may differ again when the engine is remote.

// daggerRef rewrites a canonical (client-side) registry ref to the address
// the Dagger engine resolves. Other refs pass through unchanged.
func daggerRef(ref string) string {
	chost, dhost := config.Veg.RegistryHost, config.Veg.RegistryDaggerHost
	if chost == dhost || !strings.HasPrefix(ref, chost+"/") {
		return ref
	}
	return dhost + strings.TrimPrefix(ref, chost)
}

// httpOnlyTransport forces local registry requests to use HTTP. crane.Insecure
// alone still attempts HTTPS before falling back to HTTP.
type httpOnlyTransport struct{}

func (httpOnlyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = "http"
	return http.DefaultTransport.RoundTrip(req)
}

func localRegistryOptions(ctx context.Context) []crane.Option {
	opts := []crane.Option{crane.WithContext(ctx)}
	if config.Veg.RegistryInsecure {
		opts = append(opts, crane.WithTransport(httpOnlyTransport{}))
	}
	return opts
}

func deleteRegistryManifest(ctx context.Context, repository, digest string) error {
	registry, repo, ok := strings.Cut(repository, "/")
	if !ok {
		return fmt.Errorf("invalid registry repository %q", repository)
	}
	scheme := "https"
	if config.Veg.RegistryInsecure {
		scheme = "http"
	}
	u := url.URL{
		Scheme: scheme,
		Host:   registry,
		Path:   fmt.Sprintf("/v2/%s/manifests/%s", repo, digest),
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return transport.CheckError(resp, http.StatusOK, http.StatusAccepted)
}

type Environ struct {
	Eid string `gorm:"primaryKey"`
	Tag string `gorm:"primaryKey;index:idx_environs_tag"`

	Name string
	Uri  string `gorm:"index"`

	SrcUri  string
	SrcPath string
	FromUri string
	DstPath string

	CreatedAt time.Time `gorm:"index"`
	UpdatedAt time.Time `gorm:"index"`

	// Has-Many relationship: env can have many children-env.
	// Children []Environ `gorm:"foreignKey:From;references:Uri"`

	// Has-Many relationship: A session has many events.
	// Sessions []storageEvent `gorm:"foreignKey:AppName,UserID,SessionID;references:AppName,UserID,ID"`
}

func (Environ) TableName() string {
	return "environs"
}

// EnvironStats permanently records the git branch and diff summary for an
// environ version pair. Environ versions are immutable, so a row never goes
// stale and can be reused across sessions and process restarts.
type EnvironStats struct {
	PrevUri string `gorm:"primaryKey"`
	NextUri string `gorm:"primaryKey"`

	Branch string

	AddFiles int
	ModFiles int
	DelFiles int

	AddLines int
	DelLines int

	CreatedAt time.Time `gorm:"index"`
}

func (EnvironStats) TableName() string {
	return "environ_stats"
}

// AutoMigrate runs the GORM auto-migration tool to ensure the database schema
// matches the internal storage models (e.g., storageSession, storageEvent).
//
// NOTE: This function relies on a type assertion to the concrete *databaseService
// implementation. It will return an error if the provided session.Service is
// a different implementation.
func (le *localEnviron) AutoMigrate() error {
	err := le.db.AutoMigrate(&Environ{}, &EnvironStats{})
	if err != nil {
		return fmt.Errorf("environment auto migrate failed: %w", err)
	}
	return nil
}

// LookupEnviron resolves an environment URI to its metadata and a Dagger container.
// Input: envUri (e.g. oci://host/img:tag or id:tag)
// Output: (Environ metadata, *dagger.Container, error)
func (le *localEnviron) LookupEnviron(envUri string) (Environ, *dagger.Container, error) {
	var foundEnv Environ

	if !strings.Contains(envUri, "://") {
		envUri = "oci://" + envUri
	}
	e, err := url.Parse(envUri)
	if err != nil {
		return foundEnv, nil, fmt.Errorf("lookup.parse.error: %w", err)
	}

	// fmt.Printf("LOOKUP: %s: %#+v\n", envUri, e)
	// key := fmt.Sprintf("%s%s", e.Host, e.Path)

	// if not in our registry, then it is a generic image, just return container
	if e.Host != config.Veg.RegistryHost {
		cleanUri := strings.TrimPrefix(envUri, "oci://")
		return foundEnv, le.dag.Container().From(daggerRef(cleanUri), dagger.ContainerFromOpts{NoLock: true}), nil
	}

	// extract eid and tag
	// key ~ host.docker.internal:5000/id:ver
	pathParts := strings.Split(e.Path, "/")
	if len(pathParts) < 2 {
		// shouldn't happen for our registry, but just in case
		return foundEnv, le.dag.Container().From(daggerRef(strings.TrimPrefix(envUri, "oci://")), dagger.ContainerFromOpts{NoLock: true}), nil
	}

	imgParts := strings.Split(pathParts[1], ":")
	if len(imgParts) < 2 {
		return foundEnv, nil, fmt.Errorf("lookup.error: image must have a tag: %q", envUri)
	}

	eid, tag := imgParts[0], imgParts[1]

	err = le.db.WithContext(le.ctx).
		Where(&Environ{
			Eid: eid,
			Tag: tag,
		}).
		First(&foundEnv).Error

	if err != nil {
		// If not found in database, still return a container if it's in our registry?
		// Actually, if it's in our registry, it *should* be in our database.
		// But let's be safe and return a container if we can.
		cleanUri := strings.TrimPrefix(envUri, "oci://")
		return foundEnv, le.dag.Container().From(daggerRef(cleanUri), dagger.ContainerFromOpts{NoLock: true}), nil
	}

	// Keep using the live container while this process has it. Reconstructing
	// from the published image would discard execution-time configuration such
	// as secrets, cache mounts, sockets, and bound services.
	key := eid + ":" + tag
	le.mx.RLock()
	env := le.containers[key]
	le.mx.RUnlock()
	if env != nil {
		return foundEnv, env, nil
	}

	// Fall back to the published filesystem for environments created by
	// another process. Restoring their execution-time configuration is handled
	// separately.
	cleanUri := strings.TrimPrefix(foundEnv.Uri, "oci://")
	env = le.dag.Container().From(daggerRef(cleanUri), dagger.ContainerFromOpts{NoLock: true})

	return foundEnv, env, nil
}

// EnvironRepository returns the local registry repository for an environment URI.
func EnvironRepository(envUri string) (string, bool) {
	repository, _, ok := environRepositoryTag(envUri)
	return repository, ok
}

// environRepositoryTag splits an environment URI into its local registry
// repository and tag.
func environRepositoryTag(envUri string) (string, string, bool) {
	if !strings.Contains(envUri, "://") {
		envUri = "oci://" + envUri
	}
	e, err := url.Parse(envUri)
	if err != nil || e.Host != config.Veg.RegistryHost {
		return "", "", false
	}

	path := strings.TrimPrefix(e.Path, "/")
	tag := strings.LastIndex(path, ":")
	if tag <= strings.LastIndex(path, "/") {
		return "", "", false
	}
	return e.Host + "/" + path[:tag], path[tag+1:], true
}

// DeleteEnvironment removes a single environment version (envUri's tag) from
// the registry and its database record. The manifest is only deleted when no
// other tag in the repository references it.
func (le *localEnviron) DeleteEnvironment(ctx context.Context, envUri string) error {
	repository, tag, ok := environRepositoryTag(envUri)
	if !ok {
		return fmt.Errorf("environment %q is not in the local registry", envUri)
	}

	opts := localRegistryOptions(ctx)
	ref := repository + ":" + tag
	digest, err := crane.Digest(ref, opts...)
	if err != nil {
		return fmt.Errorf("while resolving environment registry tag(%s): %w", ref, err)
	}

	tags, err := crane.ListTags(repository, opts...)
	if err != nil {
		return fmt.Errorf("while listing environment registry tags(%s): %w", repository, err)
	}
	shared := false
	for _, other := range tags {
		if other == tag {
			continue
		}
		otherDigest, err := crane.Digest(repository+":"+other, opts...)
		if err != nil {
			return fmt.Errorf("while resolving environment registry tag(%s:%s): %w", repository, other, err)
		}
		if otherDigest == digest {
			shared = true
			break
		}
	}
	if !shared {
		if err := deleteRegistryManifest(ctx, repository, digest); err != nil {
			var terr *transport.Error
			if !(errors.As(err, &terr) && terr.StatusCode == http.StatusNotFound) {
				return fmt.Errorf("while deleting environment from registry(%s@%s): %w", repository, digest, err)
			}
		}
	}

	eid := strings.TrimPrefix(repository, config.Veg.RegistryHost+"/")
	if err := le.db.WithContext(ctx).Where("eid = ? AND tag = ?", eid, tag).Delete(&Environ{}).Error; err != nil {
		return fmt.Errorf("while deleting environment from database(%s:%s): %w", eid, tag, err)
	}
	le.mx.Lock()
	delete(le.containers, eid+":"+tag)
	le.mx.Unlock()
	return nil
}

// DeleteEnvironRepository removes all versions of an environment repository
// from the registry and all of its database records.
func (le *localEnviron) DeleteEnvironRepository(ctx context.Context, repository string) error {
	if !strings.HasPrefix(repository, config.Veg.RegistryHost+"/") {
		return fmt.Errorf("repository %q is not in the local registry", repository)
	}

	opts := localRegistryOptions(ctx)
	tags, err := crane.ListTags(repository, opts...)
	if err != nil {
		return fmt.Errorf("while listing environment registry tags(%s): %w", repository, err)
	}
	// The registry only supports manifest deletion by digest, and multiple
	// tags may point at the same manifest. Resolve and dedupe digests first.
	digests := make(map[string]bool)
	for _, tag := range tags {
		ref := repository + ":" + tag
		digest, err := crane.Digest(ref, opts...)
		if err != nil {
			return fmt.Errorf("while resolving environment registry tag(%s): %w", ref, err)
		}
		digests[digest] = true
	}
	for digest := range digests {
		ref := repository + "@" + digest
		if err := deleteRegistryManifest(ctx, repository, digest); err != nil {
			var terr *transport.Error
			if errors.As(err, &terr) && terr.StatusCode == http.StatusNotFound {
				continue // manifest already gone
			}
			return fmt.Errorf("while deleting environment from registry(%s): %w", ref, err)
		}
	}

	eid := strings.TrimPrefix(repository, config.Veg.RegistryHost+"/")
	if err := le.db.WithContext(ctx).Where("eid = ?", eid).Delete(&Environ{}).Error; err != nil {
		return fmt.Errorf("while deleting environment from database(%s): %w", eid, err)
	}
	le.mx.Lock()
	for key := range le.containers {
		if strings.HasPrefix(key, eid+":") {
			delete(le.containers, key)
		}
	}
	le.mx.Unlock()
	return nil
}

// persistEnviron publishes a Dagger container to the registry and updates the database.
// Input: envUri (clean OCI reference), tEnv (initial metadata), c (the Dagger container)
func (le *localEnviron) persistEnviron(envUri string, tEnv *Environ, c *dagger.Container) (err error) {

	// fmt.Println("le.persist.input", envUri)

	// publish to persist
	cleanUri := envUri
	cleanUri = strings.TrimPrefix(cleanUri, "oci://")
	_, err = c.Publish(le.ctx, daggerRef(cleanUri))
	if err != nil {
		return fmt.Errorf("while persisting environment to registry(%s|%s): %w", envUri, cleanUri, err)
	}

	// fmt.Println("le.persist.published", true)

	// extract eid:tag envUri
	qparts := strings.Split(cleanUri, "?")
	parts := strings.Split(qparts[0], "/")
	img := parts[len(parts)-1]
	iparts := strings.Split(img, ":")

	// fmt.Println("le.persist.vars", qparts, parts, img, iparts)

	// what about from?
	if tEnv == nil {
		tEnv = &Environ{}
	}
	tEnv.Eid = iparts[0]
	tEnv.Tag = iparts[1]
	tEnv.Uri = cleanUri

	// fmt.Printf("tEnv: %#+v\n", *tEnv)

	// save to database
	err = le.db.WithContext(le.ctx).
		Save(tEnv).Error
	if err != nil {
		return fmt.Errorf("while persisting environment to database(%s): %w", envUri, err)
	}

	// fmt.Println("le.persist.database", true)

	// Publishing records the filesystem only. Retain the original Dagger value
	// so subsequent operations do not lose its execution-time configuration.
	le.mx.Lock()
	le.containers[tEnv.Eid+":"+tEnv.Tag] = c
	le.mx.Unlock()

	return nil
}

// func replaceTag(envUri, nextTag string) string {
// 	// preserve any query params
// 	qparts := strings.Split(envUri, "?")

// 	// replace tag
// 	parts := strings.Split(qparts[0], ":")
// 	parts[len(parts)-1] = nextTag

// 	// preserve any query params
// 	if len(qparts) > 1 {
// 		parts = append(parts, qparts[1:]...)
// 	}

// 	// return a new Uri
// 	return strings.Join(parts, "")
// }

// func extractPath(envUri string) (string, error) {
// 	qparts := strings.Split(envUri, "?")
// 	if len(qparts) < 2 {
// 		return "", fmt.Errorf("missing query params in Uri to extact path in: %q", envUri)
// 	}
// 	vals, err := url.ParseQuery(qparts[1])
// 	if err != nil {
// 		return "", fmt.Errorf("while parsing query params in: %q, %w", envUri, err)
// 	}
// 	path := vals.Get("path")
// 	if path == "" {
// 		return "", fmt.Errorf("empty path in: %q", envUri)
// 	}
// 	return path, nil
// }

// func extractPathEmptyOk(envUri string) (string, error) {
// 	qparts := strings.Split(envUri, "?")
// 	if len(qparts) < 2 {
// 		return "", fmt.Errorf("missing query params in Uri to extact path in: %q", envUri)
// 	}
// 	vals, err := url.ParseQuery(qparts[1])
// 	if err != nil {
// 		return "", fmt.Errorf("while parsing query params in: %q, %w", envUri, err)
// 	}
// 	path := vals.Get("path")
// 	return path, nil
// }

func (le *localEnviron) getEnvironEntry(envUri string) (Environ, error) {
	var foundEnv Environ
	e, err := url.Parse(envUri)
	if err != nil {
		return foundEnv, fmt.Errorf("database error while fetching environ: %w", err)
	}
	key := fmt.Sprintf("%s%s", e.Host, e.Path)
	// fmt.Println("le.lookup", e, key)

	err = le.db.WithContext(le.ctx).
		Where(&Environ{
			Uri: key,
		}).
		First(&foundEnv).Error

	if err != nil {
		// For any error including ErrRecordNotFound, return it as a system error.
		return foundEnv, fmt.Errorf("database error while fetching environ: %w", err)
	}

	return foundEnv, nil
}

func (le *localEnviron) listEnvironEntry() ([]Environ, error) {
	var foundEnvs []Environ

	err := le.db.WithContext(le.ctx).
		Find(&foundEnvs).Error

	if err != nil {
		// For any error including ErrRecordNotFound, return it as a system error.
		return foundEnvs, fmt.Errorf("database error while listing environs: %w", err)
	}

	return foundEnvs, nil
}
