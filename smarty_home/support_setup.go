package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

func installationHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// Called with the agent lock held. Stop waits for the bridge's local requests
// and sockets to close; no cloud acknowledgement is needed to close access.
func (a *agent) stopSupport() {
	if a.supportCancel != nil {
		a.supportCancel()
		<-a.supportDone
		a.supportCancel = nil
		a.supportDone = nil
		a.support = nil
	}
}
func (a *agent) syncSupport() {
	s := a.state.Support
	if s == nil || !s.Enabled || a.state.Disabled || a.state.Pending || !a.online || a.status["claimed"] != true || a.status["homeId"] != s.HomeID || s.AgentHash != installationHash(a.state.Credential) || a.supportToken == "" {
		a.stopSupport()
		if s != nil && !s.Enabled {
			a.revokeSupport()
		}
		return
	}
	if a.support == nil {
		a.support = newSupportBridge(*s, a.supportToken)
		ctx, cancel := context.WithCancel(context.Background())
		a.supportCancel = cancel
		a.supportDone = make(chan struct{})
		bridge, done := a.support, a.supportDone
		go func() { defer close(done); bridge.run(ctx) }()
	}
}
func (a *agent) supportCall(origin, path, credential string, body any) (map[string]any, int, error) {
	if !validOrigin(origin) {
		return nil, 0, errSupportDenied
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequest("POST", strings.TrimRight(origin, "/")+path, bytes.NewReader(encoded))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, 0, errSupportDenied
	}
	defer res.Body.Close()
	var result map[string]any
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result) != nil {
		return nil, res.StatusCode, errSupportDenied
	}
	return result, res.StatusCode, nil
}
func (a *agent) revokeSupport() {
	s := a.state.Support
	if s == nil || s.Enabled {
		return
	}
	_, status, err := a.supportCall(s.Origin, "/unenroll", s.Credential, map[string]any{})
	if err == nil || status == 401 || status == 403 {
		a.state.Support = nil
		_ = a.save()
	}
}
func (a *agent) enableSupport(code string) error {
	if a.supportToken == "" {
		return errors.New("Update the Smarty Homes app before enabling support.")
	}
	if a.state.Disabled || a.state.Pending || a.state.Credential == "" || a.state.Support != nil {
		return errors.New("Connect your home and finish any pending support removal first.")
	}
	if !tokenPattern.MatchString(code) {
		return errors.New("Paste the full support setup code from your homeowner portal.")
	}
	home, _, err := a.api("status", map[string]any{"version": version}, a.state.Credential)
	homeID, _ := home["homeId"].(string)
	if err != nil || home["claimed"] != true || !supportID.MatchString(homeID) {
		return errors.New("The homeowner must claim this home before enabling support.")
	}
	origin := a.options.SupportOrigin
	if origin == "" {
		origin = defaultSupportOrigin
	}
	enrollment := &supportEnrollment{Origin: origin, HomeID: homeID, Credential: randomToken(), AgentHash: installationHash(a.state.Credential), Enabled: false}
	// Save a disabled credential before contacting the server. If a response is
	// lost, cleanup retries safely instead of leaving an untracked enrollment.
	a.state.Support = enrollment
	if a.save() != nil {
		a.state.Support = nil
		return errors.New("Could not save support setup.")
	}
	result, _, err := a.supportCall(origin, "/enroll", code, map[string]string{"credential": enrollment.Credential})
	if err != nil || result["homeId"] != homeID {
		a.revokeSupport()
		return errors.New("Support setup was not confirmed. Create a new code for this home in your homeowner portal and try again.")
	}
	enrollment.Enabled = true
	if a.save() != nil {
		enrollment.Enabled = false
		a.revokeSupport()
		return errors.New("Could not save support setup. Remote support remains off.")
	}
	a.status = home
	a.online = true
	a.syncSupport()
	return nil
}
func (a *agent) supportStatus() map[string]any {
	enabled := a.state.Support != nil && a.state.Support.Enabled
	online, active := false, int32(0)
	if a.support != nil {
		online = a.support.online.Load()
		active = a.support.active.Load()
	}
	return map[string]any{"available": a.supportToken != "", "enabled": enabled, "online": online, "activeSessions": active, "removalPending": a.state.Support != nil && !enabled}
}
