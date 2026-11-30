package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
