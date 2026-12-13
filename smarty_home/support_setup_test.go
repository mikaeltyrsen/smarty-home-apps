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

type supportRoundTrip func(*http.Request) (*http.Response, error)

func (f supportRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func supportTestResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}
func supportAgent(t *testing.T) *agent {
	return &agent{options: options{Users: []string{"owner"}, APIOrigin: "https://api.test", SupportOrigin: "https://support.test"}, state: state{Credential: randomToken()}, supportToken: "local-private-credential", csrf: randomToken(), path: filepath.Join(t.TempDir(), "identity.json")}
}
func supportUIRequest(a *agent, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
	r.RemoteAddr = "172.30.32.2:1"
	r.Header.Set("X-Remote-User-Id", "owner")
	r.Header.Set("X-CSRF-Token", a.csrf)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.serve(w, r)
	return w
}

func TestSupportEnrollmentRequiresClaimAndSameHome(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unclaimed", true: "wrong-home"}[claimed], func(t *testing.T) {
			a := supportAgent(t)
			home := testUUID()
			enrolled, removed := false, false
			a.client = &http.Client{Transport: supportRoundTrip(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/v1/status":
					return supportTestResponse(200, string(mustJSON(map[string]any{"claimed": claimed, "homeId": home}))), nil
				case "/enroll":
					enrolled = true
					return supportTestResponse(200, string(mustJSON(map[string]string{"homeId": testUUID()}))), nil
				case "/unenroll":
					removed = true
					return supportTestResponse(200, `{"removed":true}`), nil
				}
				t.Error("unexpected request")
				return supportTestResponse(500, `{}`), nil
			})}
			if a.enableSupport(randomToken()) == nil || a.support != nil {
				t.Fatal("unsafe enrollment enabled")
			}
			if enrolled != claimed || removed != claimed {
				t.Fatal("claim boundary or mismatch cleanup failed")
			}
		})
	}
}
func TestSupportDisablePersistsOfflineAndRetries(t *testing.T) {
	a := supportAgent(t)
	a.state.Support = &supportEnrollment{Origin: "https://support.test", Credential: randomToken(), HomeID: testUUID(), AgentHash: installationHash(a.state.Credential), Enabled: true}
	a.client = &http.Client{Transport: offline{}}
	w := supportUIRequest(a, "/support-disable")
	if w.Code != 200 || a.state.Support == nil || a.state.Support.Enabled {
		t.Fatal("offline disable failed")
	}
	b, _ := os.ReadFile(a.path)
	if !strings.Contains(string(b), `"enabled":false`) {
		t.Fatal("disable was not persisted")
	}
	a.client = &http.Client{Transport: supportRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/unenroll" {
			t.Fatal("wrong cleanup target")
		}
		return supportTestResponse(200, `{"removed":true}`), nil
	})}
	a.revokeSupport()
	if a.state.Support != nil {
		t.Fatal("cleanup did not clear local identity")
	}
}
func TestSupportLostEnrollmentResponseStaysDisabled(t *testing.T) {
	a := supportAgent(t)
	a.client = &http.Client{Transport: supportRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/status" {
			return supportTestResponse(200, string(mustJSON(map[string]any{"claimed": true, "homeId": testUUID()}))), nil
		}
		return nil, os.ErrNotExist
	})}
	if a.enableSupport(randomToken()) == nil || a.state.Support == nil || a.state.Support.Enabled || a.support != nil {
		t.Fatal("unconfirmed enrollment active or cleanup credential lost")
	}
	b, _ := os.ReadFile(a.path)
	if !strings.Contains(string(b), `"enabled":false`) {
		t.Fatal("unsafe restart state")
	}
}
func TestSupportSecretsExcludedFromStatus(t *testing.T) {
	a := supportAgent(t)
	a.state.Support = &supportEnrollment{Credential: randomToken(), Enabled: true}
	r := httptest.NewRequest("GET", "/status", nil)
	r.RemoteAddr = "172.30.32.2:1"
	r.Header.Set("X-Remote-User-Id", "owner")
	w := httptest.NewRecorder()
	a.serve(w, r)
	for _, secret := range []string{a.state.Credential, a.state.Support.Credential, a.supportToken} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("secret in UI")
		}
	}
}

func TestSupportDecisionRequiresLocalOwnerAndEnrolledConnector(t *testing.T) {
	for _, owner := range []bool{false, true} {
		commands := []string{}
		core := coreDiagnosticFixture(t, owner, &commands)
		defer core.Close()
		a := supportAgent(t)
		a.options.Users = []string{"local-user"}
		a.monitor = newMonitorCollector("test-token")
		a.monitor.origin = core.URL
		home, requestID, sid := testUUID(), testUUID(), testUUID()
		a.status = map[string]any{"claimed": true, "homeId": home}
		a.state.Support = &supportEnrollment{HomeID: home, Credential: randomToken(), AgentHash: installationHash(a.state.Credential), Enabled: true}
		a.support = &supportBridge{}
		a.support.online.Store(true)
		calls := 0
		expires := time.Now().Add(20 * time.Minute).Format(time.RFC3339Nano)
		a.client = &http.Client{Transport: supportRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			var payload map[string]string
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["connectorHash"] != installationHash(a.state.Support.Credential) || r.Header.Get("Authorization") != "Bearer "+a.state.Credential {
				t.Fatal("missing connector binding")
			}
			if r.URL.Path == "/v1/support/status" {
				return supportTestResponse(200, string(mustJSON(map[string]any{"delegated": true, "request": map[string]any{"sessionId": sid, "id": requestID}}))), nil
			}
			if r.URL.Path != "/v1/support/decision" || payload["requestId"] != requestID || payload["action"] != "extend" || payload["expiresAt"] != expires {
				t.Fatal("unexpected decision")
			}
			return supportTestResponse(200, string(mustJSON(map[string]any{"sessionId": sid, "expiresAt": time.Now().Add(35 * time.Minute)}))), nil
		})}
		display := string(mustJSON(a.supportStatus(owner)))
		if strings.Contains(display, sid) || strings.Contains(display, a.state.Support.Credential) || strings.Contains(display, requestID) != owner {
			t.Fatal("incorrect request visibility")
		}
		req := httptest.NewRequest("POST", "/support/decision", strings.NewReader(string(mustJSON(map[string]string{"requestId": requestID, "action": "extend", "expiresAt": expires}))))
		req.RemoteAddr = "172.30.32.2:1"
		req.Header.Set("X-Remote-User-Id", "local-user")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", a.csrf)
		res := httptest.NewRecorder()
		a.serve(res, req)
		if owner {
			if calls != 2 || res.Code != 200 || a.support.extension.Load() == nil || a.support.extension.Load().session != sid {
				t.Fatal("owner extension not recorded")
			}
			a.state.Support.AgentHash = installationHash(randomToken())
			if a.decideSupport(requestID, "approve", expires) == nil || calls != 2 {
				t.Fatal("accepted mismatched installation")
			}
		} else if calls != 0 || res.Code != 403 {
			t.Fatal("non-owner granted access")
		}
	}
}
