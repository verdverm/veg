package ws

import (
	"encoding/json"
	"fmt"
	"log"

	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/runtime"
)

func makeChatUserMessageHandler(r *runtime.Runtime) aruntime.Handler {
	return func(ar *aruntime.Runtime, c *aruntime.Client, m *aruntime.Message) {
		var p common.ChatPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			c.Mail("chat.event.error", map[string]any{"agent": p.Agent, "error_message": fmt.Sprintf("Error unmarshaling 'chat' payload: %v", err)})
			return
		}
		p.User = c.User
		s, err := common.SessionChat(r, ar, &p)
		if err != nil {
			log.Printf("chat.msg.error.SessionChat: %v", err)
			c.Mail("chat.event.error", map[string]any{"agent": p.Agent, "error_message": fmt.Sprintf("while chatting: %v", err)})
			return
		}
		c.Mail("session.prompt.queued", s.LastPrompt)
		ensureClientPromptSubscription(ar, c, p.Sid)
	}
}

func ensureClientPromptSubscription(ar *aruntime.Runtime, c *aruntime.Client, sid string) {
	sub, created := c.EnsurePromptSubscription(sid, func() *aruntime.PromptSubscription { return ar.SubscribeSession(sid) })
	if !created || sub == nil {
		return
	}
	go func() {
		for {
			select {
			case <-sub.Done():
				return
			case update := <-sub.Updates:
				if update.Event != nil {
					c.Mail("chat.event", update.Event)
				}
				if update.Activity != nil {
					c.Mail("session.activity", update.Activity)
				}
				if update.Prompt != nil {
					name := "session.prompt." + string(update.Prompt.Status)
					if update.Prompt.Status == vegsession.PromptRunning {
						name = "session.prompt.started"
					}
					c.Mail(name, update.Prompt)
				}
				if update.Err != nil {
					c.Mail("chat.event.error", map[string]any{"sid": sid, "error_message": update.Err.Error()})
				}
			}
		}
	}()
}

func sessionCancel(r *aruntime.Runtime, c *aruntime.Client, m *aruntime.Message) {
	var p SidRequest
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		log.Printf("Error unmarshaling 'session.cancel' payload: %v", err)
		return
	}
	if err := r.InterruptPrompt(p.Sid); err != nil {
		c.Mail("session.cancel.error", map[string]string{"sid": p.Sid, "error": err.Error()})
		return
	}
	c.Mail("session.cancel.resp", map[string]string{"sid": p.Sid})
}
