package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Deliberately separate public reports from Supervisor responses. Never forward
// raw info, app inventories, logs, entity states, hostnames, addresses or tokens.
type componentReport struct {
	Available       bool    `json:"available"`
	Version         *string `json:"version"`
	LatestVersion   *string `json:"latestVersion"`
	UpdateAvailable *bool   `json:"updateAvailable"`
}
type supervisorReport struct {
	componentReport
	Healthy   *bool `json:"healthy"`
	Supported *bool `json:"supported"`
}
type storageReport struct {
	Available bool     `json:"available"`
	TotalGiB  *float64 `json:"totalGiB"`
	UsedGiB   *float64 `json:"usedGiB"`
	FreeGiB   *float64 `json:"freeGiB"`
}
type repairsReport struct {
	Available  bool `json:"available"`
	IssueCount *int `json:"issueCount"`
}
type monitoringReport struct {
	SchemaVersion int              `json:"schemaVersion"`
	Core          componentReport  `json:"core"`
	OS            componentReport  `json:"os"`
	Supervisor    supervisorReport `json:"supervisor"`
	Storage       storageReport    `json:"storage"`
	Repairs       repairsReport    `json:"repairs"`
}
type supervisorInfo struct {
	Version         *string            `json:"version"`
	LatestVersion   *string            `json:"version_latest"`
	UpdateAvailable *bool              `json:"update_available"`
	Healthy         *bool              `json:"healthy"`
	Supported       *bool              `json:"supported"`
	TotalGiB        *float64           `json:"disk_total"`
	UsedGiB         *float64           `json:"disk_used"`
	FreeGiB         *float64           `json:"disk_free"`
	Issues          *[]json.RawMessage `json:"issues"`
}
type monitorCollector struct {
	client *http.Client
	origin string
	token  string
}

var systemVersionPattern = regexp.MustCompile(`^[0-9][a-zA-Z0-9.+_-]{0,39}$`)

func cleanVersion(v *string) *string {
	if v == nil || !systemVersionPattern.MatchString(*v) {
		return nil
	}
	return v
}
func cleanGiB(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > 10000000 {
		return nil
	}
	return v
}
func (c *monitorCollector) info(path string) (supervisorInfo, bool) {
	var empty supervisorInfo
	if c.token == "" {
		return empty, false
	}
	req, err := http.NewRequest(http.MethodGet, c.origin+path, nil)
	if err != nil {
		return empty, false
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.client.Do(req)
	if err != nil {
		return empty, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return empty, false
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 524289))
	if err != nil || len(body) > 524288 {
		return empty, false
	}
	var envelope struct {
		Result string          `json:"result"`
		Data   *supervisorInfo `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil || envelope.Result != "ok" || envelope.Data == nil {
		return empty, false
	}
	return *envelope.Data, true
}
func component(info supervisorInfo, available bool) componentReport {
	return componentReport{Available: available, Version: cleanVersion(info.Version), LatestVersion: cleanVersion(info.LatestVersion), UpdateAvailable: info.UpdateAvailable}
}
func (c *monitorCollector) collect() monitoringReport {
	report := monitoringReport{SchemaVersion: 1}
	var group sync.WaitGroup
	group.Add(5)
	go func() { defer group.Done(); info, ok := c.info("/core/info"); report.Core = component(info, ok) }()
	go func() { defer group.Done(); info, ok := c.info("/os/info"); report.OS = component(info, ok) }()
	go func() {
		defer group.Done()
		info, ok := c.info("/supervisor/info")
		report.Supervisor = supervisorReport{componentReport: component(info, ok), Healthy: info.Healthy, Supported: info.Supported}
	}()
	go func() {
		defer group.Done()
		info, ok := c.info("/host/info")
		total, used, free := cleanGiB(info.TotalGiB), cleanGiB(info.UsedGiB), cleanGiB(info.FreeGiB)
		if total != nil {
			if used != nil && *used > *total {
				used = nil
			}
			if free != nil && *free > *total {
				free = nil
			}
		}
		report.Storage = storageReport{Available: ok, TotalGiB: total, UsedGiB: used, FreeGiB: free}
	}()
	go func() {
		defer group.Done()
		info, ok := c.info("/resolution/info")
		var count *int
		if info.Issues != nil && len(*info.Issues) <= 10000 {
			n := len(*info.Issues)
			count = &n
		}
		report.Repairs = repairsReport{Available: ok, IssueCount: count}
	}()
	group.Wait()
	return report
}
func newMonitorCollector(token string) *monitorCollector {
	return &monitorCollector{origin: "http://supervisor", token: token, client: &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
}
