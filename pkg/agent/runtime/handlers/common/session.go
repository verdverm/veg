package common

import (
	"context"
	"errors"
	"fmt"

	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"google.golang.org/adk/v2/session"
)

func SessionGet(ctx context.Context, ar Runtime, user, sid string) (session.Session, error) {
	resp, err := ar.GetSessionService().Get(ctx, &session.GetRequest{
		AppName:   ar.GetAppName(),
		UserID:    user,
		SessionID: sid,
	})
	if err != nil {
		return nil, err
	}

	return resp.Session, nil
}

func SessionList(ctx context.Context, ar Runtime, user string) ([]session.Session, error) {
	sessions, err := ar.GetSessionService().List(ctx, &session.ListRequest{
		AppName: ar.GetAppName(),
		UserID:  user,
	})
	if err != nil {
		return nil, err
	}

	return sessions.Sessions, nil
}

func SessionListSummaries(ctx context.Context, ar Runtime, user string) ([]vegsession.SessionSummary, error) {
	service, ok := ar.GetSessionService().(interface {
		ListSessionSummaries(context.Context, *session.ListRequest) ([]vegsession.SessionSummary, error)
	})
	if !ok {
		return nil, fmt.Errorf("session service does not support session summaries")
	}
	return service.ListSessionSummaries(ctx, &session.ListRequest{
		AppName: ar.GetAppName(),
		UserID:  user,
	})
}

func SessionDel(ctx context.Context, ar Runtime, user, sid string) error {
	service := ar.GetSessionService()
	target, err := SessionGet(ctx, ar, user, sid)
	if err != nil {
		return err
	}

	response, err := service.List(ctx, &session.ListRequest{AppName: ar.GetAppName()})
	if err != nil {
		return fmt.Errorf("while checking environment references: %w", err)
	}

	shared := make(map[string]bool)
	for _, other := range response.Sessions {
		if other.AppName() == target.AppName() && other.UserID() == target.UserID() && other.ID() == target.ID() {
			continue
		}
		for repository := range sessionEnvironRepositories(other) {
			shared[repository] = true
		}
	}

	if err := service.Delete(ctx, &session.DeleteRequest{
		AppName:   ar.GetAppName(),
		UserID:    user,
		SessionID: sid,
	}); err != nil {
		return err
	}

	var cleanupErr error
	for repository := range sessionEnvironRepositories(target) {
		if shared[repository] {
			continue
		}
		if err := environ.Client().DeleteEnvironRepository(ctx, repository); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	if cleanupErr != nil {
		return fmt.Errorf("while deleting session environments: %w", cleanupErr)
	}
	return nil
}

func sessionEnvironRepositories(sess session.Session) map[string]bool {
	repositories := make(map[string]bool)
	for _, key := range []string{"origEnv", "currEnv"} {
		value, err := sess.State().Get(key)
		if err != nil {
			continue
		}
		envUri, ok := value.(string)
		if !ok {
			continue
		}
		if repository, ok := environ.EnvironRepository(envUri); ok {
			repositories[repository] = true
		}
	}
	return repositories
}
