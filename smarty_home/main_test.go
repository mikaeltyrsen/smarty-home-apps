package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIngressAndCSRF(t *testing.T) {
	a := &agent{options: options{Users: []string{"owner"}}, csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json")}
	for _, test := range []struct {
		ip, user, method, path, csrf string
		want                         int
	}{{"10.0.0.1:1", "owner", "GET", "/status", "", 403}, {"172.30.32.2:1", "", "GET", "/status", "", 403}, {"172.30.32.2:1", "other", "GET", "/status", "", 403}, {"172.30.32.2:1", "owner", "GET", "/status", "", 200}, {"172.30.32.2:1", "owner", "POST", "/disconnect", "wrong", 403}, {"172.30.32.2:1", "owner", "POST", "/disconnect", a.csrf, 200}} {
		r := httptest.NewRequest(test.method, test.path, strings.NewReader("{}"))
		r.RemoteAddr = test.ip
		r.Header.Set("X-Remote-User-Id", test.user)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", test.csrf)
		w := httptest.NewRecorder()
		a.serve(w, r)
		if w.Code != test.want {
			t.Fatalf("%+v: got %d", test, w.Code)
		}
	}
}
func TestNoCredentialInStatus(t *testing.T) {
	a := &agent{options: options{Users: []string{"owner"}}, state: state{Credential: randomToken()}, csrf: randomToken()}
	r := httptest.NewRequest("GET", "/status", nil)
	r.RemoteAddr = "172.30.32.2:100"
	r.Header.Set("X-Remote-User-Id", "owner")
	w := httptest.NewRecorder()
	a.serve(w, r)
	if strings.Contains(w.Body.String(), a.state.Credential) {
		t.Fatal("credential exposed")
	}
}
func TestSecureOrigins(t *testing.T) {
	for _, u := range []string{"http://example.com", "https://a:b@example.com", "https://example.com/path", "https://example.com?key=secret", "https://example.com#x"} {
		if validOrigin(u) {
			t.Fatal(u)
		}
	}
	if !validOrigin("https://api.smartyhome.zctrl.io") {
		t.Fatal("valid origin rejected")
	}
}
func TestWebsiteFooterUsesConfiguredOrigin(t *testing.T) {
	for _, test := range []struct {
		name, websiteURL, wantURL, wantHost string
	}{
		{"older installation", "", "https://smartyhome.zctrl.io", "smartyhome.zctrl.io"},
		{"production", "https://smartyhome.example", "https://smartyhome.example", "smartyhome.example"},
		{"trailing slash and port", "https://preview.example:8443/", "https://preview.example:8443", "preview.example:8443"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := &agent{options: options{WebsiteURL: test.websiteURL}}
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "172.30.32.2:100"
			w := httptest.NewRecorder()
			a.serve(w, r)
			want := `<p class="footer">Learn more at <a href="` + test.wantURL + `" target="_blank" rel="noopener noreferrer">` + test.wantHost + `</a>.</p>`
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
				t.Fatalf("footer does not reflect configured website: status %d", w.Code)
			}
			if test.websiteURL != "" && strings.Contains(w.Body.String(), defaultWebsiteURL) {
				t.Fatal("development website leaked into a configured installation")
			}
		})
	}
	for _, invalid := range []string{"javascript:alert(1)", "http://example.com", "https://name:secret@example.com", "https://example.com/path", "https://example.com?token=secret"} {
		a := &agent{options: options{WebsiteURL: invalid}}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "172.30.32.2:100"
		w := httptest.NewRecorder()
		a.serve(w, r)
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), invalid) {
			t.Fatal("unsafe website configuration was rendered")
		}
	}
}
func TestIdentityPermissions(t *testing.T) {
	a := &agent{state: state{Credential: randomToken(), Disabled: true}, path: filepath.Join(t.TempDir(), "identity.json")}
	if e := a.save(); e != nil {
		t.Fatal(e)
	}
	f, e := os.Stat(a.path)
	if e != nil || f.Mode().Perm() != 0600 {
		t.Fatal("identity not private")
	}
}
func TestPausePersistsWhenOffline(t *testing.T) {
	a := &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.smartyhome.zctrl.io"}, state: state{Credential: randomToken()}, csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json"), client: &http.Client{Transport: offline{}}}
	r := httptest.NewRequest("POST", "/disconnect", strings.NewReader("{}"))
	r.RemoteAddr = "172.30.32.2:1"
	r.Header.Set("X-Remote-User-Id", "owner")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", a.csrf)
	w := httptest.NewRecorder()
	a.serve(w, r)
	if w.Code != 200 || !a.state.Disabled {
		t.Fatal("offline disconnect failed")
	}
	b, _ := os.ReadFile(a.path)
	if !strings.Contains(string(b), `"disabled":true`) {
		t.Fatal("pause not persisted")
	}
}

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, os.ErrNotExist }

func TestPairingKeepsIdentityWhenResponsesAreLost(t *testing.T) {
	a := &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.smartyhome.zctrl.io"}, csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json"), client: &http.Client{Transport: offline{}}}
	r := httptest.NewRequest("POST", "/pair", strings.NewReader(`{"setupCode":"`+randomToken()+`"}`))
	r.RemoteAddr = "172.30.32.2:1"
	r.Header.Set("X-Remote-User-Id", "owner")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", a.csrf)
	w := httptest.NewRecorder()
	a.serve(w, r)
	if w.Code != 503 || a.state.Credential == "" {
		t.Fatal("indeterminate pairing discarded its recovery identity")
	}
	b, err := os.ReadFile(a.path)
	if err != nil || !strings.Contains(string(b), a.state.Credential) {
		t.Fatal("recovery identity not persisted")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDirectClaimHandoff(t *testing.T) {
	for _, test := range []struct {
		link string
		want int
	}{
		{"https://smartyhome.example/claim-home?token=" + strings.Repeat("A", 43), 200},
		{"https://other.example/claim-home?token=" + strings.Repeat("A", 43), 502},
		{"https://smartyhome.example/claim-home?token=bad", 502},
		{"https://smartyhome.example/claim-home?token=" + strings.Repeat("A", 43) + "&next=https://other.example", 502},
	} {
		a := &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.smartyhome.example", WebsiteURL: "https://smartyhome.example"}, state: state{Credential: randomToken()}, csrf: randomToken()}
		calls := 0
		a.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Path != "/v1/claim-link" || r.Header.Get("Authorization") != "Bearer "+a.state.Credential {
				t.Fatal("unexpected claim request")
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "{}" {
				t.Fatal("claim must use stored recipient")
			}
			payload, _ := json.Marshal(map[string]string{"url": test.link, "expiresAt": time.Now().Add(15 * time.Minute).Format(time.RFC3339)})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(payload))), Header: make(http.Header)}, nil
		})}
		request := func(csrf string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "/claim-link", strings.NewReader("{}"))
			r.RemoteAddr = "172.30.32.2:1"
			r.Header.Set("X-Remote-User-Id", "owner")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-CSRF-Token", csrf)
			w := httptest.NewRecorder()
			a.serve(w, r)
			return w
		}
		if request("invalid").Code != 403 || calls != 0 {
			t.Fatal("missing CSRF protection")
		}
		w := request(a.csrf)
		if w.Code != test.want {
			t.Fatalf("claim got %d, want %d", w.Code, test.want)
		}
		if strings.Contains(w.Body.String(), a.state.Credential) {
			t.Fatal("credential leaked")
		}
	}
}
func TestOwnerSetupAndRecovery(t *testing.T) {
	approved := false
	cancelled := false
	a := &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.smartyhome.zctrl.io"}, csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json")}
	a.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		payload := map[string]any{}
		switch r.URL.Path {
		case "/v1/owner-setup":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			payload["url"] = "https://smartyhome.zctrl.io/connect-home?token=" + body["token"]
		case "/v1/owner-setup/status":
			if approved {
				payload["state"] = "connected"
			} else {
				payload["state"] = "pending"
			}
		case "/v1/status":
			payload["homeName"] = "My home"
			payload["claimed"] = true
		case "/v1/owner-setup/cancel":
			cancelled = true
		default:
			t.Fatal("unexpected path", r.URL.Path)
		}
		b, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}
	send := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		r.RemoteAddr = "172.30.32.2:1"
		r.Header.Set("X-Remote-User-Id", "owner")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", a.csrf)
		w := httptest.NewRecorder()
		a.serve(w, r)
		return w
	}
	if w := send("/owner-setup"); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if !a.state.Pending || a.state.SetupURL == "" || strings.Contains(a.state.SetupURL, a.state.Credential) {
		t.Fatal("invalid owner setup state")
	}
	a.heartbeat()
	if !a.state.Pending {
		t.Fatal("unapproved setup connected")
	}
	approved = true
	a.heartbeat()
	if a.state.Pending || !a.online || a.status["homeName"] != "My home" {
		t.Fatal("approval not detected")
	}
	if w := send("/disconnect"); w.Code != 200 || !cancelled || a.state.Credential != "" {
		t.Fatal("owner cancellation not persisted")
	}
}

func TestInstallerSetupAndRecovery(t *testing.T) {
	approved := false
	cancelled := false
	a := &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.smartyhome.zctrl.io"}, csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json")}
	a.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		payload := map[string]any{}
		switch r.URL.Path {
		case "/v1/installer-setup":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			payload["url"] = "https://smartyhome.zctrl.io/connect-installer?token=" + body["token"]
		case "/v1/owner-setup/status":
			if approved {
				payload["state"] = "connected"
			} else {
				payload["state"] = "pending"
			}
		case "/v1/status":
			payload["homeName"] = "My home"
			payload["claimed"] = true
		case "/v1/owner-setup/cancel":
			cancelled = true
		default:
			t.Fatal("unexpected path", r.URL.Path)
		}
		b, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}
	send := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		r.RemoteAddr = "172.30.32.2:1"
		r.Header.Set("X-Remote-User-Id", "owner")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", a.csrf)
		w := httptest.NewRecorder()
		a.serve(w, r)
		return w
	}
	if w := send("/installer-setup"); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if !a.state.Pending || a.state.SetupURL == "" || strings.Contains(a.state.SetupURL, a.state.Credential) {
		t.Fatal("invalid owner setup state")
	}
	a.heartbeat()
	if !a.state.Pending {
		t.Fatal("unapproved setup connected")
	}
	approved = true
	a.heartbeat()
	if a.state.Pending || !a.online || a.status["homeName"] != "My home" {
		t.Fatal("approval not detected")
	}
	if w := send("/disconnect"); w.Code != 200 || !cancelled || a.state.Credential != "" {
		t.Fatal("owner cancellation not persisted")
	}
}

func TestConnectedDashboardReportsOnlySuccessfulReceipts(t *testing.T) {
	failReport := false
	denyStatus := false
	a := &agent{options: options{APIOrigin: "https://api.smarty.example", WebsiteURL: "https://smarty.example"}, state: state{Credential: randomToken()}, monitor: &monitorCollector{}}
	a.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		code, body := 200, `{"homeId":"550e8400-e29b-41d4-a716-446655440000","lastReportAt":"2026-12-01T01:00:00Z"}`
		if r.URL.Path == "/v1/monitoring" {
			body = `{"receivedAt":"2026-12-01T02:00:00Z"}`
			if failReport {
				code = 503
				body = `{"error":"Try later"}`
			}
		}
		if r.URL.Path == "/v1/status" && denyStatus {
			code = 401
			body = `{"error":"Disconnected"}`
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	a.heartbeat()
	if a.status["lastReportAt"] != "2026-12-01T02:00:00Z" || a.reportFailed || !a.online {
		t.Fatal("successful receipt missing")
	}
	if a.portalURL() != "https://smarty.example/open-home?home=550e8400-e29b-41d4-a716-446655440000" {
		t.Fatal("home link must use configured website without credentials")
	}
	failReport = true
	a.lastMonitor = time.Time{}
	a.heartbeat()
	if a.status["lastReportAt"] != "2026-12-01T01:00:00Z" || !a.reportFailed || !a.online {
		t.Fatal("failed report must retain server-confirmed time, distinct from online heartbeat")
	}
	denyStatus = true
	a.heartbeat()
	if a.status != nil || a.online {
		t.Fatal("revoked credential must clear cached homeowner details")
	}
}
