package common

import (
	"context"
	"fmt"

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
	return ar.GetSessionService().Delete(ctx, &session.DeleteRequest{
		AppName:   ar.GetAppName(),
		UserID:    user,
		SessionID: sid,
	})
}
