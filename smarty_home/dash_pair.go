package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"
)

// Container-only listener. Never expose this on ingress or publish a host port.
func (a *agent) dashPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsPrivate() || a.monitor == nil {
		return false
	}
	card := a.monitor.dashCard(r.Context())
	if card.Status != "ready" {
		return false
	}
	var info struct {
		Result string
		Data   struct {
			IP string `json:"ip_address"`
		}
	}
	return a.monitor.readLocal(r.Context(), "/addons/"+card.Slug+"/info", &info) &&
		info.Result == "ok" && ip.Equal(net.ParseIP(info.Data.IP))
}

func (a *agent) dashPair(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || r.URL.Path != "/dash" || r.Header.Get("Origin") != "" || !a.dashPeer(r) {
		http.NotFound(w, r)
		return
	}
	var input map[string]any
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		reply(w, 400, nil)
		return
	}
	a.mu.Lock()
	credential := a.state.Credential
	active := credential != "" && !a.state.Disabled && !a.state.Pending
	client := agent{client: a.client, options: a.options, state: state{Origin: a.state.Origin}}
	a.mu.Unlock()
	if !active {
		reply(w, 409, nil)
		return
	}
	result, code, err := client.api("dash", input, credential)
	a.mu.Lock()
	active = a.state.Credential == credential && !a.state.Disabled && !a.state.Pending
	a.mu.Unlock()
	if !active || err != nil {
		if code == 409 {
			reply(w, 409, nil)
		} else {
			reply(w, 503, nil)
		}
		return
	}
	if raw, ok := result["url"].(string); ok {
		origin, _, err := websiteLink(client.options.WebsiteURL)
		token, _ := result["token"].(string)
		if err != nil || !tokenPattern.MatchString(token) || raw != strings.TrimRight(origin, "/")+"/connect-dash?token="+token {
			reply(w, 502, nil)
			return
		}
	}
	reply(w, 200, result)
}

func (a *agent) serveDash() error {
	server := &http.Server{Addr: ":8100", Handler: http.HandlerFunc(a.dashPair), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	return server.ListenAndServe()
}
