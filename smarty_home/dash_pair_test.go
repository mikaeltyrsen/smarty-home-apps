package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashPeer(t *testing.T) {
	supervisor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/supervisor/info":
			fmt.Fprint(w, `{"result":"ok","data":{"addons":[{"slug":"local_home_pad","state":"started"}]}}`)
		case "/addons/local_home_pad/info":
			fmt.Fprint(w, `{"result":"ok","data":{"ip_address":"172.30.33.8"}}`)
		default:
			t.Error("unexpected lookup")
		}
	}))
	defer supervisor.Close()
	a := agent{monitor: &monitorCollector{origin: supervisor.URL, client: supervisor.Client(), token: "fixture"}}
	for _, tc := range []struct {
		ip   string
		code int
	}{{"172.30.32.2", 404}, {"172.30.33.8", 409}, {"192.168.1.2", 404}} {
		r := httptest.NewRequest("POST", "/dash", strings.NewReader("{}"))
		r.RemoteAddr = tc.ip + ":3030"
		w := httptest.NewRecorder()
		a.dashPair(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.ip, w.Code)
		}
	}
}
