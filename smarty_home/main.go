package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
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

const version = "0.10.2"
const defaultWebsiteURL = "https://smartyhome.zctrl.io"

//go:embed web/*
var assets embed.FS
var indexPage = template.Must(template.ParseFS(assets, "web/index.html"))
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type options struct {
	APIOrigin     string   `json:"api_origin"`
	WebsiteURL    string   `json:"website_url"`
	SupportOrigin string   `json:"support_origin"`
	Users         []string `json:"authorized_user_ids"`
}
type state struct {
	Credential     string             `json:"credential"`
	Origin         string             `json:"origin"`
	Disabled       bool               `json:"disabled"`
	Pending        bool               `json:"pending"`
	SetupToken     string             `json:"setup_token,omitempty"`
	SetupURL       string             `json:"setup_url,omitempty"`
	SetupKind      string             `json:"setup_kind,omitempty"`
	SetupExpiresAt string             `json:"setup_expires_at,omitempty"`
	Support        *supportEnrollment `json:"support,omitempty"`
}
type agent struct {
	mu            sync.Mutex
	options       options
	state         state
	path          string
	csrf          string
	status        map[string]any
	online        bool
	client        *http.Client
	monitor       *monitorCollector
	lastMonitor   time.Time
	lastLogs      time.Time
	reportFailed  bool
	supportToken  string
	support       *supportBridge
	supportCancel context.CancelFunc
	supportDone   chan struct{}
}

func (a *agent) portalURL() string {
	origin, _, err := websiteLink(a.options.WebsiteURL)
	if err != nil || a.state.Disabled || a.state.Pending || a.state.Credential == "" {
		return ""
	}
	homeID, _ := a.status["homeId"].(string)
	if !regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`).MatchString(homeID) {
		return origin
	}
	return origin + "/open-home?home=" + url.QueryEscape(homeID)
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
func websiteLink(raw string) (string, string, error) {
	if raw == "" {
		raw = defaultWebsiteURL
	}
	if !validOrigin(raw) {
		return "", "", errors.New("website_url must be an HTTPS origin without a path, credentials, query, or fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", err
	}
	return strings.TrimRight(raw, "/"), u.Host, nil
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
		return nil, 0, errors.New("Cannot reach Smarty Homes. Check your internet connection and try again.")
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
	defer a.syncSupport()
	if a.state.Credential == "" {
		return
	}
	if a.state.Disabled {
		path := "disconnect"
		if a.state.SetupToken != "" {
			path = "owner-setup/cancel"
		}
		_, status, e := a.api(path, map[string]any{}, a.state.Credential)
		if e == nil || status == 401 {
			a.state = state{}
			_ = a.save()
			a.status = nil
		}
		a.online = false
		return
	}

	if a.state.Pending {
		pending, _, err := a.api("owner-setup/status", map[string]any{}, a.state.Credential)
		if err != nil {
			a.online = false
			return
		}
		if pending["state"] != "connected" {
			a.status = pending
			a.online = true
			return
		}
		a.state.Pending = false
		_ = a.save()
	}
	s, status, e := a.api("status", map[string]any{"version": version}, a.state.Credential)
	a.online = e == nil
	if status == http.StatusUnauthorized {
		a.status = nil
	}
	if e == nil {
		a.status = s
		a.shareLogs()
		if a.monitor != nil && time.Since(a.lastMonitor) >= time.Minute {
			a.lastMonitor = time.Now()
			// Only collect after successful device authentication, and keep reporting
			// failures separate from the installation's online heartbeat.
			report, _, reportErr := a.api("monitoring", a.monitor.collect(), a.state.Credential)
			a.reportFailed = reportErr != nil
			if reportErr == nil {
				a.status["lastReportAt"] = report["receivedAt"]
			}
		}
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
	if r.Method == "GET" && (r.URL.Path == "/" || r.URL.Path == "/apps.js" || r.URL.Path == "/app.js" || r.URL.Path == "/step-transition.js" || r.URL.Path == "/qr-code.js" || r.URL.Path == "/connection-card.js" || r.URL.Path == "/connected-home.js" || r.URL.Path == "/style.css") {
		if r.URL.Path == "/" {
			websiteURL, websiteHost, err := websiteLink(a.options.WebsiteURL)
			if err != nil {
				http.Error(w, "Website link is not configured correctly", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := indexPage.Execute(w, struct{ WebsiteURL, WebsiteHost string }{websiteURL, websiteHost}); err != nil {
				log.Print("Could not render app page")
			}
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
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
	if r.Method == "GET" && r.URL.Path == "/apps" {
		a.mu.Lock()
		paired := !a.state.Disabled && !a.state.Pending && a.state.Credential != ""
		monitor := a.monitor
		a.mu.Unlock()
		if !paired {
			reply(w, 403, map[string]any{"error": "Connect this home first."})
			return
		}
		reply(w, 200, monitor.localApps(r.Context()))
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "GET" && r.URL.Path == "/status" {
		owner := !a.state.Disabled && !a.state.Pending && a.state.Credential != "" && a.monitor != nil && a.monitor.isHomeOwner(user)
		reply(w, 200, map[string]any{"paired": a.state.Credential != "" && !a.state.Pending, "pending": a.state.Pending, "setupUrl": a.state.SetupURL, "setupKind": a.state.SetupKind, "setupExpiresAt": a.state.SetupExpiresAt, "setupCode": func() string {
			if a.state.Pending && !a.state.Disabled && len(a.state.SetupToken) >= 8 {
				return a.state.SetupToken[:8]
			}
			return ""
		}(), "paused": a.state.Disabled, "online": a.online, "home": a.status, "reportFailed": a.reportFailed, "portalUrl": a.portalURL(), "support": a.supportStatus(owner), "logs": a.logSettings(owner), "csrf": a.csrf})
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
		RequestID string `json:"requestId"`
		Action    string `json:"action"`
		ExpiresAt string `json:"expiresAt"`
		SetupCode string `json:"setupCode"`
		Email     string `json:"email"`
		CompanyID string `json:"companyId"`
		Enabled   *bool  `json:"enabled"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&body) != nil {
		reply(w, 400, map[string]string{"error": "Invalid request"})
		return
	}
	switch r.URL.Path {
	case "/logs/permission":
		if a.state.Disabled || a.state.Pending || a.state.Credential == "" || a.monitor == nil || body.Enabled == nil || !supportID.MatchString(body.CompanyID) || !a.monitor.isHomeOwner(user) {
			reply(w, 403, map[string]string{"error": "Only the Home Assistant owner can change log sharing here. You can also use the homeowner portal."})
			return
		}
		_, code, err := a.api("logs/permission", map[string]any{"companyId": body.CompanyID, "enabled": *body.Enabled}, a.state.Credential)
		if err != nil {
			if code < 400 {
				code = 503
			}
			reply(w, code, map[string]string{"error": "Log sharing was not saved. Check the connection and try again."})
			return
		}
		a.lastLogs = time.Time{}
		reply(w, 200, map[string]string{"message": "Log sharing saved."})
	case "/support/decision":
		if a.monitor == nil || !a.monitor.isHomeOwner(user) {
			reply(w, 403, map[string]string{"error": "Sign in as the Home Assistant owner to respond."})
			return
		}
		if err := a.decideSupport(body.RequestID, body.Action, body.ExpiresAt); err != nil {
			reply(w, 409, map[string]string{"error": err.Error()})
			return
		}
		reply(w, 200, map[string]bool{"saved": true})
	case "/support-enable":
		if err := a.enableSupport(body.SetupCode); err != nil {
			reply(w, 409, map[string]string{"error": err.Error()})
			return
		}
		reply(w, 200, map[string]string{"message": "Support is ready. Each technician still needs homeowner approval."})
	case "/support-disable":
		a.stopSupport()
		if a.state.Support != nil {
			a.state.Support.Enabled = false
			if a.save() != nil {
				reply(w, 500, map[string]string{"error": "Support stopped, but the setting could not be saved. Stop this app in Home Assistant settings before restarting it."})
				return
			}
			a.revokeSupport()
		}
		reply(w, 200, map[string]string{"message": "Remote support is off. Cloud removal will retry automatically if offline."})
	case "/owner-setup", "/installer-setup":
		kind := "owner"
		targetPath := "/connect-home"
		if r.URL.Path == "/installer-setup" {
			kind = "installer"
			targetPath = "/connect-installer"
		}
		if a.state.Pending && a.state.SetupKind != kind && !(kind == "owner" && a.state.SetupKind == "") {
			reply(w, 409, map[string]string{"error": "Cancel the current setup before changing roles."})
			return
		}
		if a.state.Credential != "" && !a.state.Pending {
			reply(w, 409, map[string]string{"error": "Disconnect the existing installation first."})
			return
		}
		if a.state.Disabled {
			reply(w, 409, map[string]string{"error": "Wait for the previous setup to finish cancelling."})
			return
		}
		if !a.state.Pending {
			a.state = state{Credential: randomToken(), Origin: a.options.APIOrigin, Pending: true, SetupToken: randomToken(), SetupKind: kind}
			if err := a.save(); err != nil {
				a.state = state{}
				reply(w, 500, map[string]string{"error": "Could not save setup."})
				return
			}
		}
		setup, _, err := a.api(kind+"-setup", map[string]any{"credential": a.state.Credential, "token": a.state.SetupToken, "version": version}, "")
		if err != nil {
			reply(w, 503, map[string]string{"error": "Could not start setup. Retry, or cancel this setup and start again."})
			return
		}
		link, _ := setup["url"].(string)
		parsed, err := url.Parse(link)
		if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Host == "" || parsed.Fragment != "" || parsed.Path != targetPath || parsed.Query().Get("token") != a.state.SetupToken {
			reply(w, 502, map[string]string{"error": "Unexpected setup address."})
			return
		}
		a.state.SetupURL = link
		a.online = true
		a.state.SetupExpiresAt, _ = setup["expiresAt"].(string)
		a.status = map[string]any{"state": "pending", "expiresAt": a.state.SetupExpiresAt}
		if err := a.save(); err != nil {
			reply(w, 500, map[string]string{"error": "Could not save setup link. Retry."})
			return
		}
		reply(w, 200, map[string]string{"message": "Finish signing in and authorize your home in Smarty Homes.", "url": link})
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
	case "/claim-link":
		if a.state.Disabled || a.state.Pending || a.state.Credential == "" {
			reply(w, 409, map[string]string{"error": "Connect the home first."})
			return
		}
		claim, _, err := a.api("claim-link", map[string]any{}, a.state.Credential)
		if err != nil {
			reply(w, 409, map[string]string{"error": "Could not open your claim. Refresh and try again."})
			return
		}
		link, _ := claim["url"].(string)
		parsed, parseErr := url.Parse(link)
		origin, _, originErr := websiteLink(a.options.WebsiteURL)
		if parseErr != nil || originErr != nil || parsed.Scheme+"://"+parsed.Host != origin || parsed.User != nil || parsed.Path != "/claim-home" || parsed.Fragment != "" || len(parsed.Query()) != 1 || len(parsed.Query()["token"]) != 1 || !tokenPattern.MatchString(parsed.Query().Get("token")) {
			reply(w, 502, map[string]string{"error": "Unexpected claim address."})
			return
		}
		reply(w, 200, claim)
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
		// Refresh the handoff after either send outcome, without waiting for a heartbeat.
		if s, _, err := a.api("status", map[string]any{"version": version}, a.state.Credential); err == nil {
			a.status = s
		}
		if e != nil {
			reply(w, 409, map[string]string{"error": e.Error()})
			return
		}
		reply(w, 200, map[string]string{"message": "Invitation sent."})
	case "/disconnect":
		a.stopSupport()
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
		path := "disconnect"
		if a.state.SetupToken != "" {
			path = "owner-setup/cancel"
		}
		_, status, e := a.api(path, map[string]any{}, a.state.Credential)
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
	if _, _, err := websiteLink(o.WebsiteURL); err != nil {
		log.Fatal(err)
	}
	if o.SupportOrigin != "" && !validOrigin(o.SupportOrigin) {
		log.Fatal("support_origin must be an HTTPS origin")
	}
	a := &agent{options: o, path: "/data/identity.json", csrf: randomToken(), client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return errors.New("API redirects are not allowed") }}}
	a.monitor = newMonitorCollector(os.Getenv("SUPERVISOR_TOKEN"))
	a.supportToken = os.Getenv("SUPERVISOR_TOKEN")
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
	go func() {
		if err := a.serveDash(); err != nil {
			log.Print("Dash pairing listener unavailable")
		}
	}()
	log.Print("Smarty Homes app started. Remote support requires homeowner enrollment and session approval.")
	server := &http.Server{Addr: ":8099", Handler: http.HandlerFunc(a.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Fatal(server.ListenAndServe())
}
