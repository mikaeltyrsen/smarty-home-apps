package main

// MCP JSON-RPC travels over the existing outbound, leased support connection.
// No listening port, separate integration, or Home Assistant token is exposed.
import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var entityID = regexp.MustCompile(`^[a-z_]+\.[a-z0-9_]+$`)
var automationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var mcpServices = map[string][]string{
	"light.turn_on":  {"brightness", "brightness_pct", "color_temp_kelvin", "rgb_color", "transition"},
	"light.turn_off": {"transition"}, "switch.turn_on": {}, "switch.turn_off": {},
	"fan.turn_on": {}, "fan.turn_off": {}, "fan.set_percentage": {"percentage"},
	"climate.set_temperature": {"temperature", "target_temp_high", "target_temp_low"},
	"climate.set_hvac_mode":   {"hvac_mode"},
	"cover.open_cover":        {}, "cover.close_cover": {}, "cover.stop_cover": {},
	"cover.set_cover_position": {"position"},
	"input_boolean.turn_on":    {}, "input_boolean.turn_off": {},
	"automation.turn_on": {}, "automation.turn_off": {"stop_actions"},
}

func mcpObject(properties map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func mcpTools() []any {
	str := func(description string) any { return map[string]any{"type": "string", "description": description} }
	tool := func(name, description string, schema any, read bool) any {
		return map[string]any{"name": name, "description": description, "inputSchema": schema, "annotations": map[string]any{"readOnlyHint": read, "destructiveHint": !read, "openWorldHint": false}}
	}
	return []any{
		tool("get_home_status", "Read this home's Home Assistant version, name, time zone and state.", mcpObject(map[string]any{}), true),
		tool("list_entities", "Find devices and automations. Returns at most 100 entities and a truncated flag; use domain or search to narrow results. No historical activity or secret attributes.", mcpObject(map[string]any{"domain": str("Optional entity domain, for example light or automation"), "search": str("Optional name or entity ID substring")}), true),
		tool("get_entity", "Read the current state and selected non-secret attributes of one entity.", mcpObject(map[string]any{"entity_id": str("Exact entity ID")}, "entity_id"), true),
		tool("get_automation", "Read one automation configuration. Find its automation_id using get_entity. Credential fields are redacted. Does not edit or run it.", mcpObject(map[string]any{"automation_id": str("Automation's configuration ID, not its entity ID")}, "automation_id"), true),
		tool("call_service", "Propose a device change or enable/disable an automation. Requires technician approval. Only explicitly supported services and exact entity IDs are accepted; no scripts, templates, locks, alarms, account changes or Supervisor commands.", mcpObject(map[string]any{
			"service":    map[string]any{"type": "string", "enum": []string{"light.turn_on", "light.turn_off", "switch.turn_on", "switch.turn_off", "fan.turn_on", "fan.turn_off", "fan.set_percentage", "climate.set_temperature", "climate.set_hvac_mode", "cover.open_cover", "cover.close_cover", "cover.stop_cover", "cover.set_cover_position", "input_boolean.turn_on", "input_boolean.turn_off", "automation.turn_on", "automation.turn_off"}},
			"entity_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 20},
			"data":       map[string]any{"type": "object", "description": "Service parameters only: brightness, brightness_pct, color_temp_kelvin, rgb_color, transition, percentage, temperature, target_temp_high, target_temp_low, hvac_mode, position or stop_actions as appropriate."},
		}, "service", "entity_ids", "data"), false),
	}
}

func (c *supportConnection) mcp(parent context.Context, m supportMessage) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	var request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	raw, err := base64.StdEncoding.DecodeString(m.Body)
	if err != nil || len(raw) > 32768 || json.Unmarshal(raw, &request) != nil || request.JSONRPC != "2.0" {
		return
	}
	// Notifications are deliberately not accepted by this request/response transport.
	if len(request.ID) == 0 {
		return
	}
	response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
	fail := func(code int, message string) { response["error"] = map[string]any{"code": code, "message": message} }
	switch request.Method {
	case "initialize":
		response["result"] = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "smarty-home", "version": "0.7.0"}}
	case "tools/list":
		response["result"] = map[string]any{"tools": mcpTools()}
	case "tools/call":
		var params struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(request.Params, &params) != nil || params.Arguments == nil {
			fail(-32602, "Invalid tool arguments")
			break
		}
		result, callErr := c.mcpCall(ctx, params.Name, params.Arguments)
		if callErr != nil {
			response["result"] = map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": callErr.Error()}}}
		} else {
			response["result"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": string(mustJSON(result))}}}
		}
	default:
		fail(-32601, "Method unavailable")
	}
	if c.active(m.Session) && ctx.Err() == nil {
		data := mustJSON(response)
		if bytes.Contains(data, []byte(c.b.localToken)) {
			data = mustJSON(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32603, "message": "Response unavailable"}})
		}
		_ = c.send(map[string]any{"type": "response", "id": m.ID, "status": 200, "body": base64.StdEncoding.EncodeToString(data)})
	}
}
func (c *supportConnection) mcpHTTP(ctx context.Context, method, path string, data any) (any, error) {
	var payload []byte
	if data != nil {
		payload = mustJSON(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.b.apiBase+path, bytes.NewReader(payload))
	if err != nil {
		return nil, errSupportDenied
	}
	req.Header.Set("Authorization", "Bearer "+c.b.localToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.b.localClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Home Assistant did not respond; a submitted change may already have happened. Check the current state before retrying")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, supportMaxBody+1))
	if err != nil || len(raw) > supportMaxBody || bytes.Contains(raw, []byte(c.b.localToken)) {
		return nil, fmt.Errorf("Home Assistant response unavailable")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("Home Assistant rejected the request (HTTP %d)", res.StatusCode)
	}
	var result any
	if json.Unmarshal(raw, &result) != nil {
		return nil, fmt.Errorf("Home Assistant returned an unreadable result; verify the current state")
	}
	return result, nil
}
func onlyArgs(args map[string]json.RawMessage, allowed ...string) bool {
	for key := range args {
		found := false
		for _, name := range allowed {
			if key == name {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func stringArg(args map[string]json.RawMessage, key string) string {
	var value string
	_ = json.Unmarshal(args[key], &value)
	return value
}
func safeEntity(v any) any {
	state, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"entity_id", "state", "last_changed", "last_updated"} {
		if value, ok := state[key]; ok {
			result[key] = value
		}
	}
	attributes := map[string]any{}
	if source, ok := state["attributes"].(map[string]any); ok {
		for _, key := range []string{"friendly_name", "unit_of_measurement", "device_class", "supported_features", "brightness", "color_temp_kelvin", "rgb_color", "temperature", "current_temperature", "hvac_modes", "hvac_action", "percentage", "current_position", "id", "mode", "current", "last_triggered"} {
			if value, ok := source[key]; ok {
				attributes[key] = value
			}
		}
	}
	result["attributes"] = attributes
	return result
}
func (c *supportConnection) mcpCall(ctx context.Context, name string, args map[string]json.RawMessage) (any, error) {
	invalid := fmt.Errorf("Unsupported tool or invalid arguments")
	switch name {
	case "get_home_status":
		if !onlyArgs(args) {
			return nil, invalid
		}
		value, err := c.mcpHTTP(ctx, "GET", "/api/config", nil)
		if err != nil {
			return nil, err
		}
		source, ok := value.(map[string]any)
		if !ok {
			return nil, invalid
		}
		result := map[string]any{}
		for _, key := range []string{"location_name", "version", "time_zone", "state", "unit_system"} {
			result[key] = source[key]
		}
		return result, nil
	case "list_entities":
		if !onlyArgs(args, "domain", "search") {
			return nil, invalid
		}
		domain, search := stringArg(args, "domain"), strings.ToLower(stringArg(args, "search"))
		if len(domain) > 40 || len(search) > 100 {
			return nil, invalid
		}
		value, err := c.mcpHTTP(ctx, "GET", "/api/states", nil)
		if err != nil {
			return nil, err
		}
		states, ok := value.([]any)
		if !ok {
			return nil, invalid
		}
		results := []any{}
		matched := 0
		for _, item := range states {
			state, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := state["entity_id"].(string)
			attrs, _ := state["attributes"].(map[string]any)
			friendly, _ := attrs["friendly_name"].(string)
			if domain != "" && !strings.HasPrefix(id, domain+".") {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(id+" "+friendly), search) {
				continue
			}
			matched++
			if len(results) < 100 {
				results = append(results, safeEntity(item))
			}
		}
		return map[string]any{"entities": results, "matched": matched, "truncated": matched > 100, "observed_at": time.Now().UTC().Format(time.RFC3339)}, nil
	case "get_entity":
		id := stringArg(args, "entity_id")
		if !onlyArgs(args, "entity_id") || !entityID.MatchString(id) || len(id) > 255 {
			return nil, invalid
		}
		value, err := c.mcpHTTP(ctx, "GET", "/api/states/"+url.PathEscape(id), nil)
		if err != nil {
			return nil, err
		}
		return safeEntity(value), nil
	case "get_automation":
		id := stringArg(args, "automation_id")
		if !onlyArgs(args, "automation_id") || !automationID.MatchString(id) {
			return nil, invalid
		}
		value, err := c.mcpHTTP(ctx, "GET", "/api/config/automation/config/"+url.PathEscape(id), nil)
		if err != nil {
			return nil, err
		}
		// Automation bodies can contain credentials inside free-form templates/text.
		// Return structure and targets only, never arbitrary service data or templates.
		return automationSummary(value), nil
	case "call_service":
		if !onlyArgs(args, "service", "entity_ids", "data") {
			return nil, invalid
		}
		service := stringArg(args, "service")
		keys, ok := mcpServices[service]
		if !ok {
			return nil, invalid
		}
		var ids []string
		var data map[string]any
		if json.Unmarshal(args["entity_ids"], &ids) != nil || len(ids) < 1 || len(ids) > 20 || json.Unmarshal(args["data"], &data) != nil || data == nil {
			return nil, invalid
		}
		domain, action, _ := strings.Cut(service, ".")
		for _, id := range ids {
			if !entityID.MatchString(id) || len(id) > 255 || !strings.HasPrefix(id, domain+".") {
				return nil, invalid
			}
		}
		for key, value := range data {
			allowed := false
			for _, k := range keys {
				if key == k {
					allowed = true
				}
			}
			if !allowed || !validServiceValue(key, value) {
				return nil, invalid
			}
		}
		// A missing required parameter must not accidentally select a service default.
		required := map[string]string{"fan.set_percentage": "percentage", "climate.set_hvac_mode": "hvac_mode", "cover.set_cover_position": "position"}
		if key := required[service]; key != "" && data[key] == nil {
			return nil, invalid
		}
		if service == "climate.set_temperature" && data["temperature"] == nil && (data["target_temp_high"] == nil || data["target_temp_low"] == nil) {
			return nil, invalid
		}
		data["entity_id"] = ids
		_, err := c.mcpHTTP(ctx, "POST", "/api/services/"+domain+"/"+action, data)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "service": service, "entity_ids": ids, "note": "Home Assistant accepted this action. Read the entity state to verify the physical result."}, nil
	default:
		return nil, invalid
	}
}
func validServiceValue(key string, value any) bool {
	if key == "stop_actions" {
		_, ok := value.(bool)
		return ok
	}
	if key == "hvac_mode" {
		s, ok := value.(string)
		return ok && strings.Contains("|off|heat|cool|heat_cool|auto|dry|fan_only|", "|"+s+"|") && s != ""
	}
	if key == "rgb_color" {
		items, ok := value.([]any)
		if !ok || len(items) != 3 {
			return false
		}
		for _, item := range items {
			n, ok := item.(float64)
			if !ok || n < 0 || n > 255 {
				return false
			}
		}
		return true
	}
	n, ok := value.(float64)
	if !ok {
		return false
	}
	switch key {
	case "brightness":
		return n >= 0 && n <= 255
	case "brightness_pct", "percentage", "position":
		return n >= 0 && n <= 100
	case "color_temp_kelvin":
		return n >= 1000 && n <= 10000
	case "transition":
		return n >= 0 && n <= 300
	case "temperature", "target_temp_high", "target_temp_low":
		return n >= 5 && n <= 95
	}
	return false
}
func automationSummary(value any) any {
	source, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"available": false}
	}
	result := map[string]any{"note": "Structure only. Templates and action data are omitted to avoid sharing embedded credentials."}
	for _, key := range []string{"id", "alias", "mode"} {
		result[key] = source[key]
	}
	var summarize func(any) any
	summarize = func(value any) any {
		switch v := value.(type) {
		case []any:
			out := []any{}
			for _, item := range v {
				out = append(out, summarize(item))
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for key, item := range v {
				switch key {
				case "platform", "trigger", "condition", "action", "service", "entity_id", "to", "from", "above", "below", "at", "event", "weekday", "target", "conditions", "sequence", "choose", "default", "delay", "for":
					out[key] = summarize(item)
				}
			}
			return out
		case string:
			if strings.Contains(v, "{{") || strings.Contains(v, "{%") || len(v) > 255 {
				return "[omitted]"
			}
			return v
		case float64, bool, nil:
			return v
		default:
			return "[omitted]"
		}
	}
	for _, key := range []string{"trigger", "triggers", "condition", "conditions", "action", "actions"} {
		if value, ok := source[key]; ok {
			result[key] = summarize(value)
		}
	}
	return result
}
