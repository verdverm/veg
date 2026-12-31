package environ

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	dagger "dagger.io/dagger/core"
	"gorm.io/gorm"
)

// DAGGER_HOST is the default Dagger engine runner host for container environments.
const DAGGER_HOST = "container://veg-dagger-engine"

type localEnviron struct {
	mx         sync.RWMutex
	ctx        context.Context
	dag        *dagger.Query
	db         *gorm.DB
	containers map[string]*dagger.Container
}

// Service is the environment service handle built over a shared Dagger query.
type Service = localEnviron

var (
	leMu sync.Mutex
	LE   *localEnviron
)

// New builds an environment service over a caller-supplied Dagger query. It
// never dials Dagger or mutates runner-host environment variables itself.
func New(ctx context.Context, db *gorm.DB, dag *dagger.Query) (*Service, error) {
	le := &localEnviron{
		ctx:        ctx,
		db:         db,
		dag:        dag,
		containers: make(map[string]*dagger.Container),
	}
	if err := le.AutoMigrate(); err != nil {
		return nil, err
	}
	return le, nil
}

// SetDefault registers le as the process-wide default for transitional
// environ.Client() callers. Only the first registration wins; subsequent
// calls return the existing default without overwriting it.
func SetDefault(le *localEnviron) *localEnviron {
	leMu.Lock()
	defer leMu.Unlock()
	if LE == nil {
		LE = le
	}
	return LE
}

func Client() *localEnviron {
	leMu.Lock()
	defer leMu.Unlock()
	if LE == nil {
		panic("EnvironmentService(dagger) has not been initialized")
	}
	return LE
}

func (le *localEnviron) ListEnvirons() ([]Environ, error) {

	var envs []Environ
	err := le.db.WithContext(le.ctx).
		Model(&Environ{}).
		Preload("Children").
		Where("tag =?", "0").
		Find(&envs).Error
	if err != nil {
		return nil, fmt.Errorf("while fetching environs from database: %w", err)
	}

	return envs, nil
}

type listEnvironTagsResponse struct {
}

func (le *localEnviron) ListEnvironTags(envUri string) ([]listEnvironTagsResponse, error) {
	return nil, nil
}

func IncrementTag(envUri string) (nextUri, nextTag string, err error) {
	// preserve any query params
	qparts := strings.Split(envUri, "?")

	// handle potential encoding in the OCI reference
	// if we don't have enough colons, try unescaping
	if strings.Count(qparts[0], ":") < 3 {
		decoded, err := url.PathUnescape(qparts[0])
		if err == nil {
			qparts[0] = decoded
		}
	}

	// replace tag
	parts := strings.Split(qparts[0], ":")
	currTag := parts[len(parts)-1]
	currInt, err := strconv.ParseInt(currTag, 10, 64)
	if err != nil {
		return "", "", err
	}
	nextTag = fmt.Sprintf("%d", currInt+1)
	parts[len(parts)-1] = nextTag
	nextUri = strings.Join(parts, ":")

	// preserve any query params
	if len(qparts) > 1 {
		newParts := append([]string{nextUri}, qparts[1:]...)
		nextUri = strings.Join(newParts, "?")
	}

	return nextUri, nextTag, nil
}

func ReplaceTag(envUri, nextTag string) string {
	// preserve any query params
	qparts := strings.Split(envUri, "?")

	// handle potential encoding in the OCI reference
	if strings.Count(qparts[0], ":") < 3 {
		decoded, err := url.PathUnescape(qparts[0])
		if err == nil {
			qparts[0] = decoded
		}
	}

	// replace tag
	parts := strings.Split(qparts[0], ":")
	parts[len(parts)-1] = nextTag
	newUri := strings.Join(parts, ":")

	// preserve any query params
	if len(qparts) > 1 {
		newParts := append([]string{newUri}, qparts[1:]...)
		newUri = strings.Join(newParts, "?")
	}

	return newUri
}
