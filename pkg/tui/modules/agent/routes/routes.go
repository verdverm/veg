// Package routes is the agent module's path vocabulary: the concrete paths it
// serves and the destination builder for a session's chat. It is a leaf so the
// pages and the module can both name a route without importing each other.
package routes

import (
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

// Prefix is the path segment the agent module owns.
const Prefix = "agent"

// List is the session list path.
const List = Prefix + "/list"

// ArgsSid is the destination argument naming a session. It is an argument, not
// a path segment: chat is a concrete path, and the session it renders is
// configuration the caller supplies.
const ArgsSid = "sid"

// Chat is the chat path. It sits beside the list, not under it: a chat
// destination is configured by args, not by nesting under the list.
const Chat = Prefix + "/chat"

// PathChat builds the destination for one session's chat.
func PathChat(sid session.SessionID) core.Destination {
	return core.Destination{Path: Chat, Args: map[string]string{ArgsSid: string(sid)}}
}
