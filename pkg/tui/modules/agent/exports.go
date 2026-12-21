package agent

import (
	"github.com/verdverm/veg/pkg/tui/modules/agent/routes"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

// The module's public names re-export the leaves, so callers compose against
// one package.
type (
	SessionID       = session.SessionID
	SessionSummary  = session.SessionSummary
	SessionSnapshot = session.SessionSnapshot
	Message         = session.Message
	Usage           = session.Usage
	Service         = session.Service
	MockStore       = session.MockStore
)

var (
	SeedSessionIDs = session.SeedSessionIDs
	ErrNotFound    = session.ErrNotFound
	NewMockStore   = session.NewMockStore
	PathChat       = routes.PathChat
)

// Prefix is the path segment this module owns.
const Prefix = routes.Prefix

// RouteList is the session list path this module serves.
const RouteList = routes.List

// ArgsSid is the destination argument naming a session.
const ArgsSid = routes.ArgsSid

// RouteChat is the chat path, configured by the sid argument.
const RouteChat = routes.Chat
