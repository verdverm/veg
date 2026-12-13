package views

import (
	"reflect"
	"testing"
	"unsafe"

	adksession "google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/config"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	"github.com/verdverm/veg/pkg/consts"
	vegruntime "github.com/verdverm/veg/pkg/runtime"
)

func TestCreateSessionUsesDefaultsAndOptionsOnce(t *testing.T) {
	tests := []struct {
		name  string
		opts  *ChatOptions
		agent string
		model string
		env   string
	}{
		{name: "configured defaults", agent: "default-agent", model: "default-model", env: "default-env"},
		{
			name:  "CLI overrides",
			opts:  &ChatOptions{Agent: "flag-agent", Model: "flag-model", Env: "flag-env", Src: "file:///flag/src"},
			agent: "flag-agent", model: "flag-model", env: "flag-env",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.NewConfig()
			cfg.Defaults = config.SessionDefaults{Agent: "default-agent", Model: "default-model", Environ: "default-env"}
			cfg.Agents["default-agent"] = config.Agent{Name: "default-agent"}
			cfg.Agents["flag-agent"] = config.Agent{Name: "flag-agent"}
			service := adksession.InMemoryService()
			ar := &aruntime.Runtime{AppName: "test", Agentic: cfg, S: service}
			sessions := make(map[string]*common.Session)
			field := reflect.ValueOf(ar).Elem().FieldByName("sessions")
			reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Set(reflect.ValueOf(sessions))
			field = reflect.ValueOf(ar).Elem().FieldByName("promptSubs")
			reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Set(reflect.MakeMap(field.Type()))
			m, err := InitialModel(&vegruntime.Runtime{Ctx: t.Context()}, ar, "chat", tt.opts)
			if err != nil {
				t.Fatal(err)
			}

			if err := m.CreateSession(); err != nil {
				t.Fatalf("CreateSession() error = %v", err)
			}
			if m.currAgent != tt.agent || m.currModel != tt.model || m.currEnvName != tt.env {
				t.Fatalf("session options = (%q, %q, %q), want (%q, %q, %q)", m.currAgent, m.currModel, m.currEnvName, tt.agent, tt.model, tt.env)
			}
			pending, ok := ar.GetSession(m.currSid)
			if !ok || pending.PendingEnv == nil {
				t.Fatal("created session has no pending environment")
			}
			if pending.PendingEnv.Name != tt.env {
				t.Fatalf("pending environment = %q, want %q", pending.PendingEnv.Name, tt.env)
			}
			resp, err := service.List(t.Context(), &adksession.ListRequest{AppName: "test", UserID: consts.VEG_DEFAULT_USER})
			if err != nil {
				t.Fatal(err)
			}
			if len(resp.Sessions) != 1 {
				t.Fatalf("created sessions = %d, want 1", len(resp.Sessions))
			}
		})
	}
}
