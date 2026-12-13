package main

// The support bridge runs in the App, not Home Assistant Core. The Supervisor
// credential is used only against fixed local endpoints and is never sent to
// the gateway/browser. Every operation requires a renewable, home-bound lease.
import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const supportMaxBody = 4 * 1024 * 1024
const defaultSupportOrigin = "https://support.smartyhome.zctrl.io"

var supportID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var errSupportDenied = errors.New("support unavailable")

type supportEnrollment struct {
	Origin     string `json:"origin"`
	HomeID     string `json:"home_id"`
	Credential string `json:"credential"`
	AgentHash  string `json:"agent_hash"`
	Enabled    bool   `json:"enabled"`
}

type supportMessage struct {
	Status  int               `json:"status"`
	Type    string            `json:"type"`
	ID      string            `json:"id"`
	Session string            `json:"session"`
	HomeID  string            `json:"homeId"`
	Name    string            `json:"technicianName"`
	Expires string            `json:"expiresAt"`
	Until   string            `json:"leaseUntil"`
	Path    string            `json:"path"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Data    string            `json:"data"`
}

type supportExtension struct {
	session string
	expires time.Time
}

type supportBridge struct {
	current                                atomic.Pointer[supportConnection]
	extension                              atomic.Pointer[supportExtension]
	extending                              atomic.Bool
	origin, homeID, credential, localToken string
	apiBase, frontendBase, websocketURL    string
	cloudClient, localClient               *http.Client
	online                                 atomic.Bool
	active                                 atomic.Int32
}

func newSupportBridge(enrollment supportEnrollment, token string) *supportBridge {
	return &supportBridge{
		origin: enrollment.Origin, homeID: enrollment.HomeID, credential: enrollment.Credential, localToken: token,
		apiBase: "http://supervisor/core", frontendBase: "http://homeassistant:8123", websocketURL: "ws://supervisor/core/websocket",
		cloudClient: &http.Client{Timeout: 10 * time.Second, CheckRedirect: noSupportRedirect},
		// Never send the local administrator credential through an environment proxy.
		localClient: &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 15 * time.Second, CheckRedirect: noSupportRedirect},
	}
}

func noSupportRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func (b *supportBridge) run(ctx context.Context) {
	if !validOrigin(b.origin) || !supportID.MatchString(b.homeID) || !tokenPattern.MatchString(b.credential) || b.localToken == "" {
		return
	}
	for ctx.Err() == nil {
		conn, _, err := websocket.Dial(ctx, strings.TrimRight(b.origin, "/")+"/connector", &websocket.DialOptions{
			HTTPClient: b.cloudClient, HTTPHeader: http.Header{"Authorization": {"Bearer " + b.credential}}, CompressionMode: websocket.CompressionDisabled,
		})
		if err == nil {
			b.serveConnection(ctx, conn)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

type supportLease struct {
	name              string
	expires, deadline time.Time
	ctx               context.Context
	cancel            context.CancelFunc
}
type supportJob struct {
	session string
	cancel  context.CancelFunc
	input   chan string
}
type supportConnection struct {
	b        *supportBridge
	peer     *websocket.Conn
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	sessions map[string]*supportLease
	ended    map[string]bool
	jobs     map[string]*supportJob
	wg       sync.WaitGroup
}

func (b *supportBridge) serveConnection(parent context.Context, peer *websocket.Conn) {
	ctx, cancel := context.WithCancel(parent)
	c := &supportConnection{b: b, peer: peer, ctx: ctx, cancel: cancel, sessions: map[string]*supportLease{}, ended: map[string]bool{}, jobs: map[string]*supportJob{}}
	peer.SetReadLimit(6 * 1024 * 1024)
	stop := context.AfterFunc(ctx, func() { peer.CloseNow() })
	b.current.Store(c)
	defer b.current.Store(nil)
	b.online.Store(true)
	defer func() {
		cancel()
		stop()
		peer.CloseNow()
		b.online.Store(false)
		c.mu.Lock()
		for id := range c.sessions {
			c.endLocked(id)
		}
		c.mu.Unlock()
		c.wg.Wait()
	}()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.mu.Lock()
				for id, s := range c.sessions {
					if !time.Now().Before(s.deadline) || !time.Now().Before(s.expires) {
						c.endLocked(id)
					}
				}
				c.mu.Unlock()
			}
		}
	}()
	for {
		kind, raw, err := peer.Read(ctx)
		if err != nil || kind != websocket.MessageText {
			return
		}
		var message supportMessage
		if json.Unmarshal(raw, &message) != nil || c.handle(message) != nil {
			return
		}
	}
}

func (c *supportConnection) send(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// A final defense against an upstream endpoint reflecting the local token.
	if bytes.Contains(raw, []byte(c.b.localToken)) {
		c.cancel()
		return errSupportDenied
	}
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()
	err = c.peer.Write(ctx, websocket.MessageText, raw)
	if err != nil {
		c.cancel()
	}
	return err
}

func (c *supportConnection) endLocked(id string) {
	if s := c.sessions[id]; s != nil {
		s.cancel()
		delete(c.sessions, id)
		c.b.active.Add(-1)
	}
	if len(c.ended) < 256 {
		c.ended[id] = true
	} else {
		c.cancel()
	}
}
func (c *supportConnection) activeLocked(id string) *supportLease {
	s := c.sessions[id]
	if s != nil && (!time.Now().Before(s.deadline) || !time.Now().Before(s.expires)) {
		c.endLocked(id)
		return nil
	}
	return s
}
func (c *supportConnection) active(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeLocked(id) != nil && c.ctx.Err() == nil
}

func (c *supportConnection) handle(m supportMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.Type == "lease" {
		now := time.Now()
		expires, e1 := time.Parse(time.RFC3339Nano, m.Expires)
		until, e2 := time.Parse(time.RFC3339Nano, m.Until)
		remaining := min(until.Sub(now), expires.Sub(now))
		if e1 != nil || e2 != nil || !supportID.MatchString(m.ID) || m.HomeID != c.b.homeID || remaining <= 0 || remaining > 25*time.Second || expires.After(now.Add(3605*time.Second)) || len(m.Name) < 1 || len(m.Name) > 400 || c.ended[m.ID] {
			return errSupportDenied
		}
		s := c.activeLocked(m.ID)
		if c.ended[m.ID] {
			return errSupportDenied
		}
		if s != nil && s.name != m.Name {
			return errSupportDenied
		}
		// A gateway renewal cannot extend consent. Require the matching
		// receipt from the separate, owner-initiated decision request.
		if s != nil && !s.expires.Equal(expires) {
			approval := c.b.extension.Load()
			if approval == nil || approval.session != m.ID || !approval.expires.Equal(expires) || !expires.After(s.expires) {
				// A renewal can arrive while the approval response is in flight.
				// Keep the previous deadline, including its short lease limit.
				if c.b.extending.Load() {
					return nil
				}
				return errSupportDenied
			}
			s.expires = expires
		}
		if s == nil {
			if len(c.sessions) >= 2 {
				return errSupportDenied
			}
			ctx, cancel := context.WithCancel(c.ctx)
			s = &supportLease{name: m.Name, expires: expires, ctx: ctx, cancel: cancel}
			c.sessions[m.ID] = s
			c.b.active.Add(1)
		}
		// Add preserves a monotonic deadline even if the system clock jumps back.
		s.deadline = now.Add(remaining)
		return nil
	}
	if !supportID.MatchString(m.Session) {
		return errSupportDenied
	}
	if m.Type == "end" {
		c.endLocked(m.Session)
		return nil
	}
	if !supportID.MatchString(m.ID) {
		return errSupportDenied
	}
	if m.Type == "cancel" || m.Type == "ws-close" {
		if j := c.jobs[m.ID]; j != nil {
			if j.session != m.Session {
				return errSupportDenied
			}
			j.cancel()
		}
		return nil
	}
	s := c.activeLocked(m.Session)
	if s == nil {
		return errSupportDenied
	}
	if m.Type == "ws-data" {
		j := c.jobs[m.ID]
		if j == nil {
			return nil
		}
		if j.session != m.Session || j.input == nil || len(m.Data) > 1024*1024 {
			return errSupportDenied
		}
		select {
		case j.input <- m.Data:
			return nil
		default:
			return errSupportDenied
		}
	}
	if (m.Type != "http" && m.Type != "ws-open" && m.Type != "mcp") || c.jobs[m.ID] != nil || len(c.jobs) >= 64 {
		return errSupportDenied
	}
	ctx, cancel := context.WithCancel(s.ctx)
	j := &supportJob{session: m.Session, cancel: cancel}
	if m.Type == "ws-open" {
		count := 0
		for _, job := range c.jobs {
			if job.input != nil {
				count++
			}
		}
		if count >= 8 {
			cancel()
			return errSupportDenied
		}
		j.input = make(chan string, 32)
	}
	c.jobs[m.ID] = j
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		defer func() { c.mu.Lock(); delete(c.jobs, m.ID); c.mu.Unlock() }()
		if m.Type == "mcp" {
			c.mcp(ctx, m)
		} else if m.Type == "http" {
			c.http(ctx, m)
		} else {
			c.websocket(ctx, m, j.input)
		}
	}()
	return nil
}

func supportPath(raw string) (string, bool) {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\x00%") {
		return "", false
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return "", false
		}
	}
	path := u.Path
	for _, p := range []string{"/auth", "/onboarding", "/_smarty", "/api/smarty_home_support", "/api/hassio", "/api/config/auth", "/api/onboarding"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return "", false
		}
	}
	if strings.HasPrefix(path, "/api/hassio_") || strings.HasSuffix(path, "service_worker.js") {
		return "", false
	}
	return path, true
}

func (c *supportConnection) http(parent context.Context, m supportMessage) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	respond := func(status int, headers map[string]string, body []byte) {
		if !c.active(m.Session) || ctx.Err() != nil {
			return
		}
		if bytes.Contains(body, []byte(c.b.localToken)) {
			status = 502
			headers = nil
			body = []byte("Support response unavailable")
		}
		_ = c.send(map[string]any{"type": "response", "id": m.ID, "status": status, "headers": headers, "body": base64.StdEncoding.EncodeToString(body)})
	}
	path, valid := supportPath(m.Path)
	if !valid || !strings.Contains("|GET|HEAD|POST|PUT|PATCH|DELETE|", "|"+m.Method+"|") {
		respond(403, nil, []byte("Unavailable in support sessions"))
		return
	}
	body, err := base64.StdEncoding.DecodeString(m.Body)
	if err != nil || len(body) > supportMaxBody {
		respond(413, nil, nil)
		return
	}
	base := c.b.frontendBase
	isAPI := path == "/api" || strings.HasPrefix(path, "/api/")
	if isAPI {
		base = c.b.apiBase
	} else if m.Method != "GET" && m.Method != "HEAD" {
		respond(403, nil, nil)
		return
	}
	req, err := http.NewRequestWithContext(ctx, m.Method, base+m.Path, bytes.NewReader(body))
	if err != nil {
		respond(400, nil, nil)
		return
	}
	for _, h := range []string{"accept", "content-type"} {
		if value := m.Headers[h]; value != "" {
			req.Header.Set(h, value)
		}
	}
	if isAPI {
		req.Header.Set("Authorization", "Bearer "+c.b.localToken)
	}
	res, err := c.b.localClient.Do(req)
	if err != nil {
		respond(502, nil, []byte("Home Assistant unavailable"))
		return
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, supportMaxBody+1))
	if err != nil || len(data) > supportMaxBody {
		respond(502, nil, nil)
		return
	}
	headers := map[string]string{"content-type": res.Header.Get("Content-Type")}
	if location := res.Header.Get("Location"); location != "" {
		if _, ok := supportPath(location); !ok {
			respond(502, nil, nil)
			return
		}
		headers["location"] = location
	}
	if strings.Contains(headers["content-type"], "text/html") {
		if pos := bytes.Index(bytes.ToLower(data), []byte("<head>")); pos >= 0 {
			insert := []byte(`<script src="/_smarty/bootstrap.js"></script>`)
			out := make([]byte, 0, len(data)+len(insert))
			out = append(out, data[:pos+6]...)
			out = append(out, insert...)
			data = append(out, data[pos+6:]...)
		}
	}
	respond(res.StatusCode, headers, data)
}

func supportWSData(raw, token string) ([]byte, any, error) {
	var data map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &data) != nil || data == nil {
		return nil, nil, errSupportDenied
	}
	var kind string
	if json.Unmarshal(data["type"], &kind) != nil {
		return nil, nil, errSupportDenied
	}
	if kind == "auth" {
		return []byte(`{"type":"auth","access_token":` + string(mustJSON(token)) + `}`), nil, nil
	}
	if (strings.HasPrefix(kind, "auth/") && kind != "auth/current_user") || strings.HasPrefix(kind, "config/auth/") || strings.HasPrefix(kind, "hassio/") || strings.HasPrefix(kind, "supervisor/") {
		return nil, map[string]any{"id": data["id"], "type": "result", "success": false, "error": map[string]string{"code": "unauthorized", "message": "Account and Supervisor changes are unavailable during support."}}, nil
	}
	return []byte(raw), nil, nil
}
func mustJSON(v any) []byte { raw, _ := json.Marshal(v); return raw }

func (c *supportConnection) websocket(parent context.Context, m supportMessage, input <-chan string) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer func() { _ = c.send(map[string]string{"type": "ws-close", "id": m.ID}) }()
	ws, _, err := websocket.Dial(ctx, c.b.websocketURL, &websocket.DialOptions{HTTPClient: c.b.localClient, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(supportMaxBody)
	stop := context.AfterFunc(ctx, func() { ws.CloseNow() })
	defer stop()
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case raw := <-input:
				if !c.active(m.Session) {
					return
				}
				data, denied, err := supportWSData(raw, c.b.localToken)
				if err != nil {
					return
				}
				if denied != nil {
					if c.send(map[string]any{"type": "ws-data", "id": m.ID, "data": string(mustJSON(denied))}) != nil {
						return
					}
					continue
				}
				writeCtx, done := context.WithTimeout(ctx, 5*time.Second)
				err = ws.Write(writeCtx, websocket.MessageText, data)
				done()
				if err != nil {
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-writerDone }()
	for {
		kind, data, err := ws.Read(ctx)
		if err != nil || kind != websocket.MessageText || !c.active(m.Session) {
			return
		}
		if bytes.Contains(data, []byte(c.b.localToken)) {
			return
		}
		if c.send(map[string]string{"type": "ws-data", "id": m.ID, "data": string(data)}) != nil {
			return
		}
	}
}
