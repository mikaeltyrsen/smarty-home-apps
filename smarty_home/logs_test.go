package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/coder/websocket"
)

func logFixture(message string) map[string]any {
	return map[string]any{"timestamp": float64(1796900000), "level": "WARNING", "name": "homeassistant.components.test", "message": []any{message}, "exception": "private traceback", "source": []any{"private/file", 12}}
}

func TestDiagnosticReportsRedactAndBoundPrivateFields(t *testing.T) {
	if len(utf16.Encode([]rune(cleanDiagnosticMessage(strings.Repeat("😀", 1000))))) > 1000 {
		t.Fatal("Unicode message exceeds API limit")
	}
	values := []any{logFixture("Failed to reach https://name:password@example.test/path?key=secret"), logFixture("Contact owner@example.test at https://example.test/path"), logFixture("Bearer abcdefghijklmnopqrstuvwxyz"), logFixture(strings.Repeat("long ", 400))}
	invalid := logFixture("debug data")
	invalid["level"] = "INFO"
	values = append(values, invalid)
	report := parseDiagnosticLogs(values)
	if !report.Available || len(report.Entries) != 4 {
		t.Fatalf("unexpected report: %+v", report)
	}
	raw, _ := json.Marshal(report)
	for _, secret := range []string{"private traceback", "private/file", "owner@example.test", "https://", "abcdefghijklmnopqrstuvwxyz"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private value exported:", secret)
		}
	}
	for _, entry := range report.Entries {
		if len([]rune(entry.Message)) > 1000 {
			t.Fatal("unbounded message")
		}
	}
	values = nil
	for n := 0; n < 120; n++ {
		entry := logFixture("test")
		entry["timestamp"] = float64(1796900000 + n)
		values = append(values, entry)
	}
	report = parseDiagnosticLogs(values)
	if len(report.Entries) != 100 || report.Entries[0].Timestamp >= report.Entries[99].Timestamp {
		t.Fatal("report did not retain newest 100 entries in order")
	}
	if cleanDiagnosticMessage("first line\npassword=hidden") != "[Message redacted: may contain credentials]" {
		t.Fatal("multiline secret leaked")
	}
}

func coreDiagnosticFixture(t *testing.T, owner bool, commands *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/core/websocket" {
			t.Errorf("unexpected Core path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := context.Background()
		send := func(value any) { raw, _ := json.Marshal(value); _ = c.Write(ctx, websocket.MessageText, raw) }
		send(map[string]any{"type": "auth_required"})
		_, raw, err := c.Read(ctx)
		if err != nil {
			return
		}
		var auth map[string]any
		_ = json.Unmarshal(raw, &auth)
		if auth["access_token"] != "test-token" {
			t.Error("invalid local auth")
		}
		send(map[string]any{"type": "auth_ok"})
		_, raw, err = c.Read(ctx)
		if err != nil {
			return
		}
		var request map[string]any
		_ = json.Unmarshal(raw, &request)
		command, _ := request["type"].(string)
		*commands = append(*commands, command)
		var result any
		switch command {
		case "config/auth/list":
			result = []any{map[string]any{"id": "local-user", "is_owner": owner, "is_active": true, "system_generated": false}}
		case "system_log/list":
			result = []any{logFixture("Integration unavailable")}
		default:
			t.Errorf("unexpected command: %s", command)
		}
		send(map[string]any{"id": 1, "type": "result", "success": true, "result": result})
	}))
}

func TestLocalLogPermissionRequiresActualHomeAssistantOwner(t *testing.T) {
	for _, owner := range []bool{false, true} {
		commands := []string{}
		core := coreDiagnosticFixture(t, owner, &commands)
		collector := newMonitorCollector("test-token")
		collector.origin = core.URL
		mutations := 0
		cloud := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/logs/permission" {
				t.Errorf("unexpected cloud path: %s", r.URL.Path)
			}
			mutations++
			reply(w, 200, map[string]any{"enabled": true})
		}))
		a := &agent{options: options{Users: []string{"local-user"}, APIOrigin: cloud.URL}, state: state{Credential: randomToken()}, csrf: randomToken(), monitor: collector, client: cloud.Client(), path: filepath.Join(t.TempDir(), "state.json")}
		request := httptest.NewRequest("POST", "/logs/permission", strings.NewReader(`{"companyId":"00000000-0000-4000-8000-000000000001","enabled":true}`))
		request.RemoteAddr = "172.30.32.2:1"
		request.Header.Set("X-Remote-User-Id", "local-user")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-CSRF-Token", a.csrf)
		response := httptest.NewRecorder()
		a.serve(response, request)
		if owner {
			if response.Code != 200 || mutations != 1 {
				t.Fatalf("owner unable to save: %d", response.Code)
			}
		} else if response.Code != 403 || mutations != 0 {
			t.Fatal("installer granted log access")
		}
		if len(commands) != 1 || commands[0] != "config/auth/list" {
			t.Fatal("permission change did not verify Core identity")
		}
		cloud.Close()
		core.Close()
	}
}

func TestLogCollectionRequiresFreshConsentAndNeverOpensSupport(t *testing.T) {
	commands := []string{}
	core := coreDiagnosticFixture(t, true, &commands)
	defer core.Close()
	collector := newMonitorCollector("test-token")
	collector.origin = core.URL
	enabled, uploads := false, 0
	cloud := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/logs/settings":
			grants := []string{}
			if enabled {
				grants = append(grants, "00000000-0000-4000-8000-000000000001")
			}
			reply(w, 200, map[string]any{"grants": grants})
		case "/v1/logs":
			uploads++
			reply(w, 200, map[string]any{})
		default:
			t.Errorf("unexpected cloud operation %s", r.URL.Path)
		}
	}))
	defer cloud.Close()
	a := &agent{options: options{APIOrigin: cloud.URL}, state: state{Credential: randomToken()}, monitor: collector, client: cloud.Client()}
	a.shareLogs()
	if len(commands) != 0 || uploads != 0 {
		t.Fatal("read logs before consent")
	}
	enabled = true
	a.lastLogs = a.lastLogs.Add(-2 * time.Minute)
	a.shareLogs()
	if len(commands) != 1 || commands[0] != "system_log/list" || uploads != 1 {
		t.Fatal("consented logs not uploaded")
	}
	if a.support != nil || a.state.Support != nil {
		t.Fatal("log sharing opened support")
	}
	a.shareLogs()
	if uploads != 1 {
		t.Fatal("collection not rate bounded")
	}
	enabled = false
	a.lastLogs = a.lastLogs.Add(-2 * time.Minute)
	a.shareLogs()
	if uploads != 1 || len(commands) != 1 {
		t.Fatal("revocation did not stop local collection")
	}
}
