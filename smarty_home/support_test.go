package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func testUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func TestSupportPathAndCredentialCommands(t *testing.T) {
	for _, p := range []string{"//evil.test/x", "https://evil.test", "/api/../auth/token", "/api/%2e%2e/auth/token", "/%2561uth/token", "/%61uth/token", "/api/hassio_auth", "/api/hassio/ingress", "/onboarding", "/api/onboarding/users", "/x\\y", "/_smarty/token", "/service_worker.js"} {
		if _, ok := supportPath(p); ok {
			t.Errorf("allowed %s", p)
		}
	}
	for _, p := range []string{"/", "/?external_auth=1", "/api/config", "/frontend_latest/app.js", "/config/devices/dashboard"} {
		if _, ok := supportPath(p); !ok {
			t.Errorf("denied %s", p)
		}
	}
	for _, kind := range []string{"auth/long_lived_access_token", "auth/refresh_tokens", "config/auth/create", "config/auth/delete", "hassio/app/start", "supervisor/api"} {
		data, denied, err := supportWSData(string(mustJSON(map[string]any{"id": 1, "type": kind})), "private-token")
		if err != nil || denied == nil || data != nil {
			t.Errorf("command escaped %s", kind)
		}
	}
	for _, raw := range []string{`[{"id":1,"type":"config/auth/create"}]`, `null`, `{"type":4}`, `{bad`} {
		if _, _, err := supportWSData(raw, "private"); err == nil {
			t.Errorf("malformed or batch accepted %s", raw)
		}
	}
	data, _, err := supportWSData(`{"type":"auth","access_token":"attacker-value","other":"ignored"}`, "local-secret")
	if err != nil || strings.Contains(string(data), "attacker") || !strings.Contains(string(data), "local-secret") {
		t.Fatal("local authentication not substituted")
	}
}

func TestSupportLeaseScopeExpiryAndReplay(t *testing.T) {
	newConnection := func() (*supportConnection, supportMessage) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		home := testUUID()
		c := &supportConnection{b: &supportBridge{homeID: home}, ctx: ctx, cancel: cancel, sessions: map[string]*supportLease{}, ended: map[string]bool{}, jobs: map[string]*supportJob{}}
		return c, supportMessage{Type: "lease", ID: testUUID(), HomeID: home, Name: "Technician", Expires: time.Now().Add(time.Minute).Format(time.RFC3339Nano), Until: time.Now().Add(time.Second).Format(time.RFC3339Nano)}
	}
	for _, mutation := range []func(*supportMessage){func(m *supportMessage) { m.HomeID = testUUID() }, func(m *supportMessage) { m.Until = time.Now().Add(26 * time.Second).Format(time.RFC3339Nano) }, func(m *supportMessage) { m.Until = time.Now().Add(-time.Second).Format(time.RFC3339Nano) }, func(m *supportMessage) { m.Expires = time.Now().Add(2 * time.Hour).Format(time.RFC3339Nano) }, func(m *supportMessage) { m.Expires = "invalid" }} {
		c, m := newConnection()
		mutation(&m)
		if c.handle(m) == nil {
			t.Fatal("invalid lease accepted")
		}
	}
	c, m := newConnection()
	if c.handle(m) != nil {
		t.Fatal("valid lease rejected")
	}
	changed := m
	changed.Name = "Other"
	if c.handle(changed) == nil {
		t.Fatal("identity changed")
	}
	changed = m
	changed.Expires = time.Now().Add(2 * time.Minute).Format(time.RFC3339Nano)
	if c.handle(changed) == nil {
		t.Fatal("consent extended")
	}
	c.b.extension.Store(&supportExtension{session: testUUID(), expires: time.Now().Add(2 * time.Minute)})
	if c.handle(changed) == nil {
		t.Fatal("wrong receipt allowed")
	}
	expires, _ := time.Parse(time.RFC3339Nano, changed.Expires)
	c.b.extension.Store(&supportExtension{session: m.ID, expires: expires})
	if c.handle(changed) != nil || !c.sessions[m.ID].expires.Equal(expires) {
		t.Fatal("owner-approved extension denied")
	}
	if c.handle(m) == nil {
		t.Fatal("old lease replayed after extension")
	}
	leaseCtx := c.sessions[m.ID].ctx
	if c.handle(supportMessage{Type: "end", Session: m.ID}) != nil || leaseCtx.Err() == nil {
		t.Fatal("end did not cancel local work")
	}
	if c.handle(m) == nil {
		t.Fatal("ended session replayed")
	}
}

type supportFixture struct {
	b             *supportBridge
	peer          *websocket.Conn
	ctx           context.Context
	read          chan supportMessage
	closed        chan struct{}
	auth          chan string
	localClosed   chan struct{}
	httpStarted   chan struct{}
	httpClosed    chan struct{}
	apiCalls      atomic.Int32
	frontendCalls atomic.Int32
}

func newSupportFixture(t *testing.T) *supportFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f := &supportFixture{ctx: ctx, read: make(chan supportMessage, 100), closed: make(chan struct{}), auth: make(chan string, 8), localClosed: make(chan struct{}, 8), httpStarted: make(chan struct{}, 8), httpClosed: make(chan struct{}, 8)}
	localToken := "local-supervisor-credential-that-must-not-leave"
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/websocket" {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer ws.CloseNow()
			defer func() { f.localClosed <- struct{}{} }()
			_ = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_required"}`))
			for {
				_, data, err := ws.Read(ctx)
				if err != nil {
					return
				}
				var m map[string]any
				if json.Unmarshal(data, &m) != nil {
					return
				}
				if m["type"] == "auth" {
					value, _ := m["access_token"].(string)
					f.auth <- value
					_ = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_ok"}`))
				} else {
					_ = ws.Write(ctx, websocket.MessageText, data)
				}
			}
		}
		if strings.HasPrefix(r.URL.Path, "/core/api") {
			f.apiCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer "+localToken {
				http.Error(w, "bad local identity", 401)
				return
			}
			switch r.URL.Path {
			case "/core/api/reflect":
				fmt.Fprint(w, localToken)
				return
			case "/core/api/slow":
				f.httpStarted <- struct{}{}
				<-r.Context().Done()
				f.httpClosed <- struct{}{}
				return
			case "/core/api/redirect":
				w.Header().Set("Location", "https://outside.invalid/escape")
				w.WriteHeader(302)
				return
			}
			w.Header().Set("Set-Cookie", "never-forward")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		f.frontendCalls.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("credential sent to frontend")
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head></head><body>Home</body></html>")
	}))
	peerReady := make(chan *websocket.Conn, 1)
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		peerReady <- ws
		for {
			kind, raw, err := ws.Read(ctx)
			if err != nil {
				close(f.closed)
				return
			}
			if kind != websocket.MessageText {
				return
			}
			if strings.Contains(string(raw), localToken) {
				t.Error("local credential leaked")
			}
			var m supportMessage
			_ = json.Unmarshal(raw, &m)
			f.read <- m
		}
	}))
	f.b = newSupportBridge(supportEnrollment{Origin: gateway.URL, HomeID: testUUID(), Credential: randomToken()}, localToken)
	f.b.cloudClient = gateway.Client()
	f.b.apiBase = local.URL + "/core"
	f.b.frontendBase = local.URL
	f.b.websocketURL = strings.Replace(local.URL, "http:", "ws:", 1) + "/core/websocket"
	done := make(chan struct{})
	go func() { defer close(done); f.b.run(ctx) }()
	select {
	case f.peer = <-peerReady:
	case <-time.After(3 * time.Second):
		t.Fatal("no connector")
	}
	t.Cleanup(func() { cancel(); <-done; gateway.Close(); local.Close() })
	return f
}
func (f *supportFixture) send(t *testing.T, m supportMessage) {
	t.Helper()
	if err := f.peer.Write(f.ctx, websocket.MessageText, mustJSON(m)); err != nil {
		t.Fatal(err)
	}
}
func (f *supportFixture) next(t *testing.T) supportMessage {
	t.Helper()
	select {
	case m := <-f.read:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("missing bridge response")
		return supportMessage{}
	}
}
func waitSupport(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("local operation stayed open")
	}
}
func (f *supportFixture) lease(t *testing.T, d time.Duration) string {
	id := testUUID()
	f.send(t, supportMessage{Type: "lease", ID: id, HomeID: f.b.homeID, Name: "Tech", Expires: time.Now().Add(time.Minute).Format(time.RFC3339Nano), Until: time.Now().Add(d).Format(time.RFC3339Nano)})
	return id
}

func TestSupportHTTPFixedTargetsAndNoTokenLeak(t *testing.T) {
	f := newSupportFixture(t)
	sid := f.lease(t, 10*time.Second)
	for _, path := range []string{"/api/config", "/", "/api/reflect", "/api/redirect", "/%61uth/token", "//evil.test/path"} {
		f.send(t, supportMessage{Type: "http", ID: testUUID(), Session: sid, Path: path, Method: "GET", Headers: map[string]string{"authorization": "attacker", "cookie": "not-forwarded"}})
		m := f.next(t)
		data, _ := base64.StdEncoding.DecodeString(m.Body)
		want := 200
		if path == "/api/reflect" || path == "/api/redirect" {
			want = 502
		}
		if path == "/%61uth/token" || path == "//evil.test/path" {
			want = 403
		}
		if m.Status != want {
			t.Errorf("%s status %d, want %d", path, m.Status, want)
		}
		if strings.Contains(string(data), f.b.localToken) || m.Headers["set-cookie"] != "" {
			t.Fatal("credential forwarded")
		}
		if path == "/" && !strings.Contains(string(data), "/_smarty/bootstrap.js") {
			t.Fatal("auth bootstrap missing")
		}
		if path == "/api/config" && string(data) != `{"ok":true}` {
			t.Fatal("API unavailable")
		}
		if path == "/api/reflect" && strings.Contains(string(data), "local-supervisor") {
			t.Fatal("reflection leak")
		}
	}
	if f.apiCalls.Load() != 3 || f.frontendCalls.Load() != 1 {
		t.Fatal("disallowed target reached local server")
	}
}

func TestSupportLocalExpiryClosesInflightHTTPAndWebSocket(t *testing.T) {
	f := newSupportFixture(t)
	sid := f.lease(t, time.Second)
	stream := testUUID()
	f.send(t, supportMessage{Type: "ws-open", ID: stream, Session: sid})
	// Deliberately send auth immediately, before the independent local handshake.
	f.send(t, supportMessage{Type: "ws-data", ID: stream, Session: sid, Data: `{"type":"auth","access_token":"browser-marker"}`})
	select {
	case token := <-f.auth:
		if token != f.b.localToken {
			t.Fatal("wrong local token")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("authentication race")
	}
	f.send(t, supportMessage{Type: "http", ID: testUUID(), Session: sid, Path: "/api/slow", Method: "GET"})
	waitSupport(t, f.httpStarted)
	waitSupport(t, f.localClosed)
	waitSupport(t, f.httpClosed)
	if f.b.active.Load() != 0 || !f.b.online.Load() {
		t.Fatal("expiry must be local while gateway stays connected")
	}
}

func TestSupportRejectsUnapprovedAndWrongHome(t *testing.T) {
	for _, wrongHome := range []bool{false, true} {
		t.Run(fmt.Sprint(wrongHome), func(t *testing.T) {
			f := newSupportFixture(t)
			if wrongHome {
				f.send(t, supportMessage{Type: "lease", ID: testUUID(), HomeID: testUUID(), Name: "Tech", Expires: time.Now().Add(time.Minute).Format(time.RFC3339Nano), Until: time.Now().Add(time.Second).Format(time.RFC3339Nano)})
			} else {
				f.send(t, supportMessage{Type: "http", ID: testUUID(), Session: testUUID(), Path: "/api/config", Method: "GET"})
			}
			waitSupport(t, f.closed)
			if f.apiCalls.Load() != 0 {
				t.Fatal("unapproved local access")
			}
		})
	}
}

func TestSupportDisconnectClosesLocalWebSocket(t *testing.T) {
	f := newSupportFixture(t)
	sid := f.lease(t, 20*time.Second)
	stream := testUUID()
	f.send(t, supportMessage{Type: "ws-open", ID: stream, Session: sid})
	f.send(t, supportMessage{Type: "ws-data", ID: stream, Session: sid, Data: `{"type":"auth"}`})
	select {
	case <-f.auth:
	case <-time.After(3 * time.Second):
		t.Fatal("no auth")
	}
	f.peer.CloseNow()
	waitSupport(t, f.localClosed)
}
