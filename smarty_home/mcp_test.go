package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func args(raw string) map[string]json.RawMessage {
	var result map[string]json.RawMessage
	_ = json.Unmarshal([]byte(raw), &result)
	return result
}
func TestMCPToolsValidateBeforeHomeAssistant(t *testing.T) {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { count++; w.Write([]byte(`[]`)) }))
	defer server.Close()
	c := &supportConnection{b: &supportBridge{apiBase: server.URL, localToken: "private-test-token", localClient: server.Client()}}
	for _, raw := range []string{
		`{"service":"shell_command.run","entity_ids":["shell_command.run"],"data":{}}`,
		`{"service":"light.turn_on","entity_ids":["switch.hall"],"data":{}}`,
		`{"service":"light.turn_on","entity_ids":["light.hall"],"data":{"entity_id":"all"}}`,
		`{"service":"light.turn_on","entity_ids":["light.hall"],"data":{"brightness":999}}`,
		`{"service":"climate.set_temperature","entity_ids":["climate.home"],"data":{}}`,
		`{"service":"climate.set_hvac_mode","entity_ids":["climate.home"],"data":{"hvac_mode":"{{token}}"}}`,
	} {
		if _, err := c.mcpCall(context.Background(), "call_service", args(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if _, err := c.mcpCall(context.Background(), "get_entity", args(`{"entity_id":"../../auth"}`)); err == nil {
		t.Fatal("accepted traversal")
	}
	if _, err := c.mcpCall(context.Background(), "get_automation", args(`{"automation_id":"../secrets"}`)); err == nil {
		t.Fatal("accepted automation traversal")
	}
	if count != 0 {
		t.Fatal("invalid arguments reached HA")
	}
}
func TestMCPOnlyReturnsSelectedStateFieldsAndApprovedTargets(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-test-token" {
			t.Error("local credential missing")
		}
		if r.URL.Path == "/api/services/light/turn_on" {
			_ = json.NewDecoder(r.Body).Decode(&received)
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`[{"entity_id":"light.hall","state":"off","attributes":{"friendly_name":"Hall","password":"never-share","entity_picture":"https://private.test/camera?token=hidden"}}]`))
	}))
	defer server.Close()
	c := &supportConnection{b: &supportBridge{apiBase: server.URL, localToken: "private-test-token", localClient: server.Client()}}
	result, err := c.mcpCall(context.Background(), "list_entities", args(`{"domain":"light"}`))
	if err != nil {
		t.Fatal(err)
	}
	output := string(mustJSON(result))
	if strings.Contains(output, "never-share") || strings.Contains(output, "private.test") {
		t.Fatal("private attributes returned")
	}
	if _, err = c.mcpCall(context.Background(), "call_service", args(`{"service":"light.turn_on","entity_ids":["light.hall"],"data":{"brightness_pct":50}}`)); err != nil {
		t.Fatal(err)
	}
	if string(mustJSON(received["entity_id"])) != `["light.hall"]` || received["brightness_pct"] != float64(50) {
		t.Fatal("wrong service arguments")
	}
}
func TestMCPAutomationOmitsEmbeddedSecrets(t *testing.T) {
	var input any
	json.Unmarshal([]byte(`{"alias":"Hall","mode":"single","triggers":[{"trigger":"state","entity_id":"binary_sensor.hall","to":"on"}],"actions":[{"action":"notify.phone","data":{"message":"secret-token"}},{"action":"{{ secret }}","target":{"entity_id":"light.hall"}}]}`), &input)
	out := string(mustJSON(automationSummary(input)))
	if strings.Contains(out, "secret") || !strings.Contains(out, "binary_sensor.hall") {
		t.Fatal(out)
	}
}
func TestMCPWireRequiresLeaseAndNeverReturnsLocalToken(t *testing.T) {
	f := newSupportFixture(t)
	// Existing fixture transport validates the same lease-bound job path as HTTP.
	sid := f.lease(t, 10*time.Second)
	payload := base64.StdEncoding.EncodeToString([]byte(`{"jsonrpc":"2.0","id":"test","method":"tools/list"}`))
	f.send(t, supportMessage{Type: "mcp", ID: "81f683a8-b1c7-48f4-b626-60814cd44643", Session: sid, Body: payload})
	response := f.next(t)
	raw, err := base64.StdEncoding.DecodeString(response.Body)
	if err != nil || response.Status != 200 || !strings.Contains(string(raw), "call_service") || strings.Contains(string(raw), f.b.localToken) {
		t.Fatal("invalid MCP response")
	}
	f.send(t, supportMessage{Type: "end", Session: sid})
	f.send(t, supportMessage{Type: "mcp", ID: testUUID(), Session: sid, Body: payload})
	waitSupport(t, f.closed)
}
