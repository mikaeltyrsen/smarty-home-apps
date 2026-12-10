package main

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/coder/websocket"
)

type diagnosticEntry struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}
type diagnosticReport struct {
	Available bool              `json:"available"`
	Entries   []diagnosticEntry `json:"entries"`
}

// Only fixed read-only commands use this connection; it is not a general proxy.
func (c *monitorCollector) diagnosticCommand(command string) ([]any, bool) {
	if c.token == "" || (command != "config/auth/list" && command != "system_log/list") {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	origin := strings.Replace(strings.Replace(c.origin, "https://", "wss://", 1), "http://", "ws://", 1)
	conn, _, err := websocket.Dial(ctx, origin+"/core/websocket", &websocket.DialOptions{HTTPClient: c.client})
	if err != nil {
		return nil, false
	}
	defer conn.CloseNow()
	conn.SetReadLimit(524288)
	read := func() map[string]any {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return nil
		}
		var result map[string]any
		if json.Unmarshal(raw, &result) != nil {
			return nil
		}
		return result
	}
	if read()["type"] != "auth_required" {
		return nil, false
	}
	auth, _ := json.Marshal(map[string]any{"type": "auth", "access_token": c.token})
	if conn.Write(ctx, websocket.MessageText, auth) != nil || read()["type"] != "auth_ok" {
		return nil, false
	}
	request, _ := json.Marshal(map[string]any{"id": 1, "type": command})
	if conn.Write(ctx, websocket.MessageText, request) != nil {
		return nil, false
	}
	result := read()
	if result["type"] != "result" || result["success"] != true || result["id"] != float64(1) {
		return nil, false
	}
	values, ok := result["result"].([]any)
	return values, ok
}

// Identity comes only from trusted ingress, then is checked against Core. Merely
// being an authorized app user (for example an installer) cannot grant consent.
func (c *monitorCollector) isHomeOwner(user string) bool {
	if user == "" {
		return false
	}
	users, ok := c.diagnosticCommand("config/auth/list")
	if !ok {
		return false
	}
	for _, value := range users {
		person, ok := value.(map[string]any)
		if ok && person["id"] == user && person["is_owner"] == true && person["is_active"] == true && person["system_generated"] == false {
			return true
		}
	}
	return false
}

func (a *agent) logSettings(user string) map[string]any {
	result := map[string]any{"settings": []any{}, "canManage": false, "available": false}
	if a.state.Disabled || a.state.Pending || a.state.Credential == "" || a.client == nil {
		return result
	}
	settings, _, err := a.api("logs/settings", map[string]any{}, a.state.Credential)
	if err != nil {
		return result
	}
	result["available"] = true
	result["settings"] = settings["settings"]
	result["canManage"] = a.monitor != nil && a.monitor.isHomeOwner(user)
	return result
}

var diagnosticSource = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,160}$`)
var diagnosticANSI = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
var diagnosticURL = regexp.MustCompile(`(?i)\b(?:https?|wss?|mqtts?)://[^\s<>"']+`)
var diagnosticEmail = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`)
var diagnosticSecret = regexp.MustCompile(`(?i)(?:authorization|bearer|password|passwd|secret|api[_-]?key|(?:access_|refresh_)?token|cookie)\b`)
var diagnosticOpaque = regexp.MustCompile(`[A-Za-z0-9_+/=-]{32,}`)

func cleanDiagnosticMessage(message string) string {
	// Inspect the whole message before trimming so multiline secrets cannot leak.
	if diagnosticSecret.MatchString(message) {
		return "[Message redacted: may contain credentials]"
	}
	message = diagnosticANSI.ReplaceAllString(message, "")
	message = diagnosticURL.ReplaceAllString(message, "[URL redacted]")
	message = diagnosticEmail.ReplaceAllString(message, "[email redacted]")
	message = diagnosticOpaque.ReplaceAllString(message, "[value redacted]")
	message = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, message)
	runes := []rune(message)
	if len(utf16.Encode(runes)) > 1000 {
		units, end := 0, 0
		for end < len(runes) {
			width := 1
			if runes[end] > 0xffff {
				width = 2
			}
			if units+width > 997 {
				break
			}
			units += width
			end++
		}
		message = string(runes[:end]) + "..."
	}
	return message
}

// Build an allowlisted report. Never upload raw responses, exception tracebacks,
// file paths, user lists or historical device activity.
func parseDiagnosticLogs(values []any) diagnosticReport {
	report := diagnosticReport{Available: true, Entries: []diagnosticEntry{}}
	for _, value := range values {
		entry, ok := value.(map[string]any)
		if !ok {
			continue
		}
		level, _ := entry["level"].(string)
		source, _ := entry["name"].(string)
		stamp, validStamp := entry["timestamp"].(float64)
		messages, validMessages := entry["message"].([]any)
		if !validStamp || math.IsNaN(stamp) || math.IsInf(stamp, 0) || stamp < 0 || stamp > 253402300799 || !validMessages || len(messages) == 0 || !diagnosticSource.MatchString(source) || (level != "WARNING" && level != "ERROR" && level != "CRITICAL") {
			continue
		}
		// Home Assistant retains a small set of distinct messages per recurring error.
		// Share the most recently retained message, keeping the report bounded.
		message, ok := messages[len(messages)-1].(string)
		if !ok {
			continue
		}
		report.Entries = append(report.Entries, diagnosticEntry{time.Unix(int64(stamp), 0).UTC().Format(time.RFC3339), level, source, cleanDiagnosticMessage(message)})
	}
	sort.SliceStable(report.Entries, func(i, j int) bool { return report.Entries[i].Timestamp < report.Entries[j].Timestamp })
	if len(report.Entries) > 100 {
		report.Entries = report.Entries[len(report.Entries)-100:]
	}
	return report
}

func (c *monitorCollector) collectLogs() diagnosticReport {
	values, ok := c.diagnosticCommand("system_log/list")
	if !ok {
		return diagnosticReport{Entries: []diagnosticEntry{}}
	}
	return parseDiagnosticLogs(values)
}

func (a *agent) shareLogs() {
	if a.monitor == nil || time.Since(a.lastLogs) < time.Minute {
		return
	}
	a.lastLogs = time.Now()
	settings, _, err := a.api("logs/settings", map[string]any{}, a.state.Credential)
	if err != nil {
		return
	}
	grants, ok := settings["grants"].([]any)
	if !ok || len(grants) == 0 {
		return
	}
	// Never read logs without a fresh, server-verified consent grant.
	report := a.monitor.collectLogs()
	for _, grant := range grants {
		id, ok := grant.(string)
		if !ok {
			continue
		}
		_, _, _ = a.api("logs", map[string]any{"grantId": id, "report": report}, a.state.Credential)
	}
}
