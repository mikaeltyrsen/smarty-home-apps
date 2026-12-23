package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsIngress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("expected authenticated read")
		}
		switch r.URL.Path {
		case "/core/api/config":
			fmt.Fprint(w, `{"components":["smarty_scene_designer","other_private_component"]}`)
		case "/supervisor/info":
			fmt.Fprint(w, `{"result":"ok","data":{"addons":[{"slug":"local_private"},{"slug":"ab123456_home_pad","state":"started","version":"0.3.93","update_available":true}]}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	a := &agent{options: options{Users: []string{"owner"}}, monitor: &monitorCollector{client: server.Client(), origin: server.URL, token: "fixture"}}
	request := func(user string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/apps", nil)
		r.RemoteAddr = "172.30.32.2:8080"
		r.Header.Set("X-Remote-User-Id", user)
		w := httptest.NewRecorder()
		a.serve(w, r)
		return w
	}
	if request("owner").Code != 403 {
		t.Fatal("unpaired access")
	}
	a.state.Credential = "paired"
	if request("guest").Code != 403 {
		t.Fatal("unauthorized access")
	}
	w := request("owner")
	body := w.Body.String()
	if w.Code != 200 || strings.Count(body, "ready") != 2 || !strings.Contains(body, "0.3.93") || !strings.Contains(body, `"update":true`) || strings.Contains(body, "private") || strings.Contains(body, "fixture") {
		t.Fatal(body)
	}
	a.state.Disabled = true
	if request("owner").Code != 403 {
		t.Fatal("paused access")
	}
}
func TestAppDiscoveryPartialFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/core/api/config" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprint(w, `{"result":"ok","data":{"addons":[{"slug":"../home_pad","state":"started"},{"slug":"local_home_pad","state":"stopped","version":"invalid data"}]}}`)
	}))
	defer server.Close()
	c := &monitorCollector{client: server.Client(), origin: server.URL, token: "fixture"}
	cards := c.localApps(t.Context())
	if cards["scenes"].Status != "unknown" || cards["dash"].Status != "installed" || cards["dash"].Version != nil {
		t.Fatal(cards)
	}
}
