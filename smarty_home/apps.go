package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
)

// Local ingress only. Never include these fields in monitoring or support reports.
type appCard struct {
	Status  string  `json:"status"`
	Slug    string  `json:"slug,omitempty"`
	Version *string `json:"version,omitempty"`
	Update  bool    `json:"update,omitempty"`
}

var dashSlug = regexp.MustCompile(`^([a-z0-9]+_)?home_pad$`)

func (c *monitorCollector) localApps(ctx context.Context) map[string]appCard {
	cards := map[string]appCard{"scenes": {Status: "unknown"}, "dash": {Status: "unknown"}}
	if c == nil || c.token == "" {
		return cards
	}
	var config struct {
		Components []string `json:"components"`
	}
	if c.readLocal(ctx, "/core/api/config", &config) && config.Components != nil {
		status := "inactive"
		if slices.Contains(config.Components, "smarty_scene_designer") {
			status = "ready"
		}
		cards["scenes"] = appCard{Status: status}
	}
	cards["dash"] = c.dashCard(ctx)
	return cards
}

func (c *monitorCollector) dashCard(ctx context.Context) appCard {
	dash := appCard{Status: "unknown"}
	var supervisor struct {
		Result string
		Data   struct {
			Addons []struct {
				Slug, State string
				Version     *string
				Update      bool `json:"update_available"`
			}
		}
	}
	if c.readLocal(ctx, "/supervisor/info", &supervisor) && supervisor.Result == "ok" && supervisor.Data.Addons != nil {
		dash = appCard{Status: "inactive"}
		for _, app := range supervisor.Data.Addons {
			if !dashSlug.MatchString(app.Slug) {
				continue
			}
			card := appCard{Status: "installed", Version: cleanVersion(app.Version), Update: app.Update, Slug: app.Slug}
			if app.State == "started" {
				card.Status = "ready"
			}
			dash = card
			if card.Status == "ready" {
				break
			}
		}
	}
	return dash
}

func (c *monitorCollector) readLocal(ctx context.Context, path string, out any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+path, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 524289))
	return err == nil && len(body) <= 524288 && json.Unmarshal(body, out) == nil
}
