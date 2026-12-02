package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
