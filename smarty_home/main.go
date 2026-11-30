package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const version = "0.1.1"

//go:embed web/*
var assets embed.FS
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type options struct {
	APIOrigin string   `json:"api_origin"`
	Users     []string `json:"authorized_user_ids"`
}
type state struct {
	Credential string `json:"credential"`
	Origin     string `json:"origin"`
	Disabled   bool   `json:"disabled"`
}
type agent struct {
	mu      sync.Mutex
	options options
	state   state
	path    string
	csrf    string
	status  map[string]any
	online  bool
	client  *http.Client
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func validOrigin(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}
func (a *agent) save() error {
	b, e := json.Marshal(a.state)
	if e != nil {
		return e
	}
	tmp := a.path + ".tmp"
	if e = os.WriteFile(tmp, b, 0600); e != nil {
		return e
	}
	return os.Rename(tmp, a.path)
}
func (a *agent) api(path string, body any, credential string) (map[string]any, int, error) {
	b, e := json.Marshal(body)
	if e != nil {
		return nil, 0, e
	}
	origin := a.options.APIOrigin
	if a.state.Origin != "" {
		origin = a.state.Origin
	}
	if !validOrigin(origin) {
		return nil, 0, errors.New("API requires HTTPS")
	}
	req, e := http.NewRequest("POST", strings.TrimRight(origin, "/")+"/v1/"+path, bytes.NewReader(b))
	if e != nil {
		return nil, 0, e
	}
	req.Header.Set("Content-Type", "application/json")
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	r, e := a.client.Do(req)
	if e != nil {
		return nil, 0, errors.New("Cannot reach Smarty Home. Check your internet connection and try again.")
	}
	defer r.Body.Close()
	var result map[string]any
	if e = json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&result); e != nil {
		return nil, r.StatusCode, errors.New("Unexpected API response")
	}
	if r.StatusCode >= 300 {
		message, _ := result["error"].(string)
		if message == "" {
			message = "Request failed"
		}
		return result, r.StatusCode, errors.New(message)
	}
	return result, r.StatusCode, nil
}
func (a *agent) heartbeat() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Credential == "" {
		return
	}
	if a.state.Disabled {
		_, status, e := a.api("disconnect", map[string]any{}, a.state.Credential)
		if e == nil || status == 401 {
			a.state = state{}
			_ = a.save()
			a.status = nil
		}
		a.online = false
		return
	}
	s, _, e := a.api("status", map[string]any{"version": version}, a.state.Credential)
	a.online = e == nil
	if e == nil {
		a.status = s
	}
}
func reply(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}
func (a *agent) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'")
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if host != "172.30.32.2" {
		http.Error(w, "Ingress required", 403)
		return
	}
	user := r.Header.Get("X-Remote-User-Id")
	authorized := false
	for _, id := range a.options.Users {
		if id != "" && id == user {
			authorized = true
		}
	}
	if r.Method == "GET" && (r.URL.Path == "/" || r.URL.Path == "/app.js" || r.URL.Path == "/style.css") {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		b, e := assets.ReadFile("web/" + name)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(name, ".js") {
			w.Header().Set("Content-Type", "application/javascript")
		} else if strings.HasSuffix(name, ".css") {
			w.Header().Set("Content-Type", "text/css")
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		_, _ = w.Write(b)
		return
	}
	if !authorized {
		reply(w, 403, map[string]any{"error": "A Home Assistant administrator must add your user ID to this app’s authorized_user_ids setting.", "userId": user})
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "GET" && r.URL.Path == "/status" {
		reply(w, 200, map[string]any{"paired": a.state.Credential != "", "paused": a.state.Disabled, "online": a.online, "home": a.status, "csrf": a.csrf})
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(a.csrf)) != 1 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		reply(w, 403, map[string]string{"error": "Refresh this page and try again."})
		return
	}
	var body struct {
		SetupCode string `json:"setupCode"`
		Email     string `json:"email"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&body) != nil {
		reply(w, 400, map[string]string{"error": "Invalid request"})
		return
	}
	switch r.URL.Path {
	case "/pair":
		if a.state.Credential != "" {
			reply(w, 409, map[string]string{"error": "Disconnect the existing installation first."})
			return
		}
		if !tokenPattern.MatchString(body.SetupCode) {
			reply(w, 400, map[string]string{"error": "Paste the full setup code from the installer portal."})
			return
		}
		a.state = state{Credential: randomToken(), Origin: a.options.APIOrigin}
		if e := a.save(); e != nil {
			a.state = state{}
			reply(w, 500, map[string]string{"error": "Could not save installation identity."})
			return
		}
		_, pairStatus, e := a.api("pair", map[string]any{"setupCode": body.SetupCode, "credential": a.state.Credential, "version": version}, "")
		if e != nil { // A lost response must not strand a successfully paired identity.
			s, checkStatus, check := a.api("status", map[string]any{"version": version}, a.state.Credential)
			if check != nil {
				if pairStatus >= 400 && pairStatus < 500 && checkStatus == 401 {
					a.state = state{}
					_ = a.save()
					reply(w, 409, map[string]string{"error": e.Error()})
				} else {
					// Keep the saved identity until recovery or explicit disconnect.
					// The server may have committed pairing before the response was lost.
					reply(w, 503, map[string]string{"error": "Connection confirmation is pending. We’ll retry automatically. Disconnect this app before trying another setup code."})
				}
				return
			}
			a.status = s
		}
		s, _, err := a.api("status", map[string]any{"version": version}, a.state.Credential)
		a.online = err == nil
		if err == nil {
			a.status = s
		}
		message := "Home connected. Remote support remains closed."
		if a.status != nil && a.status["claimed"] == false {
			_, _, err = a.api("invitation", map[string]any{}, a.state.Credential)
			if err != nil {
				message = "Home connected, but the invitation could not be sent. Use Send invitation to retry."
			} else {
				message = "Home connected. The customer’s invitation is on its way."
			}
		}
		reply(w, 200, map[string]string{"message": message})
	case "/invitation":
		if a.state.Disabled || a.state.Credential == "" {
			reply(w, 409, map[string]string{"error": "Connect the home first."})
			return
		}
		payload := map[string]any{}
		if body.Email != "" {
			payload["email"] = body.Email
		}
		_, _, e := a.api("invitation", payload, a.state.Credential)
		if e != nil {
			reply(w, 409, map[string]string{"error": e.Error()})
			return
		}
		reply(w, 200, map[string]string{"message": "Invitation sent. Any previous invitation has been replaced."})
	case "/disconnect":
		if a.state.Credential == "" {
			reply(w, 200, map[string]bool{"disconnected": true})
			return
		}
		a.state.Disabled = true
		if e := a.save(); e != nil {
			reply(w, 500, map[string]string{"error": "Could not save the disconnected state. Stop the app from Home Assistant settings."})
			return
		}
		a.online = false
		_, status, e := a.api("disconnect", map[string]any{}, a.state.Credential)
		if e == nil || status == 401 {
			a.state = state{}
			_ = a.save()
			a.status = nil
		}
		reply(w, 200, map[string]string{"message": "Connection stopped locally. If offline, cloud revocation will retry automatically."})
	default:
		http.NotFound(w, r)
	}
}
func main() {
	var o options
	b, e := os.ReadFile("/data/options.json")
	if e != nil || json.Unmarshal(b, &o) != nil || !validOrigin(o.APIOrigin) {
		log.Fatal("Valid HTTPS api_origin and authorized_user_ids options are required")
	}
	a := &agent{options: o, path: "/data/identity.json", csrf: randomToken(), client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return errors.New("API redirects are not allowed") }}}
	if b, e = os.ReadFile(a.path); e == nil {
		if json.Unmarshal(b, &a.state) != nil {
			log.Fatal("Installation identity is invalid; restore it before starting")
		}
	} else if !os.IsNotExist(e) {
		log.Fatal("Cannot read installation identity")
	}
	_ = os.MkdirAll(filepath.Dir(a.path), 0700)
	go func() {
		for {
			a.heartbeat()
			time.Sleep(30 * time.Second)
		}
	}()
	log.Print("Smarty Home app started. No Home Assistant controls or remote tunnel enabled.")
	server := &http.Server{Addr: ":8099", Handler: http.HandlerFunc(a.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Fatal(server.ListenAndServe())
}
