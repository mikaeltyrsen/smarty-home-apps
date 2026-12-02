package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMonitoringOnlyExportsSelectedSystemFields(t *testing.T) {
	var mu sync.Mutex
	paths := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("Unexpected method or authentication")
		}
		mu.Lock()
		paths[r.URL.Path] = true
		mu.Unlock()
		data := map[string]any{"version": "2026.11.1", "version_latest": "2026.12.0", "update_available": true, "healthy": true, "supported": true, "disk_total": 128, "disk_used": 32, "disk_free": 96, "issues": []any{map[string]any{"private": "private-issue-detail"}}, "hostname": "private-host", "ip_address": "private-address", "addons": []any{map[string]any{"options": "private-password"}}}
		json.NewEncoder(w).Encode(map[string]any{"result": "ok", "data": data})
	}))
	defer server.Close()
	collector := newMonitorCollector("private-token")
	collector.origin = server.URL
	report := collector.collect()
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "private-") {
		t.Fatal("Private Supervisor information leaked")
	}
	if len(paths) != 5 || !paths["/core/info"] || !paths["/os/info"] || !paths["/host/info"] || !paths["/supervisor/info"] || !paths["/resolution/info"] {
		t.Fatalf("Unexpected endpoints: %v", paths)
	}
	if !report.Core.Available || report.Core.Version == nil || !(*report.Core.UpdateAvailable) || report.Repairs.IssueCount == nil || *report.Repairs.IssueCount != 1 || *report.Storage.FreeGiB != 96 {
		t.Fatalf("Unexpected report: %s", raw)
	}
}
func TestMonitoringUnavailableIsNotHealthyAndRedirectsAreBlocked(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/core/info":
			http.Error(w, "private-error", 403)
		case "/os/info":
			http.Redirect(w, r, "/private-target", 302)
		case "/supervisor/info":
			w.Write([]byte(`{"result":"ok","data":{"healthy":false,"supported":true,"version":"private-invalid"}}`))
		case "/host/info":
			w.Write([]byte(`{"result":"ok","data":{"disk_total":100,"disk_used":120,"disk_free":-1}}`))
		case "/resolution/info":
			w.Write([]byte(`{"result":"error","data":{"issues":[]}}`))
		default:
			t.Error("Followed an unexpected endpoint")
		}
	}))
	defer server.Close()
	collector := newMonitorCollector("token")
	collector.origin = server.URL
	report := collector.collect()
	if report.Core.Available || report.OS.Available || report.Repairs.Available || report.Repairs.IssueCount != nil {
		t.Fatal("Unavailable data reported as successful")
	}
	if report.Supervisor.Version != nil || report.Supervisor.Healthy == nil || *report.Supervisor.Healthy {
		t.Fatal("Invalid version or incorrect health")
	}
	if report.Storage.UsedGiB != nil || report.Storage.FreeGiB != nil {
		t.Fatal("Invalid storage exported")
	}
	collector.token = ""
	report = collector.collect()
	if report.Supervisor.Available {
		t.Fatal("Missing token must be unavailable")
	}
}
func TestMonitoringTimeoutIsBounded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(40 * time.Millisecond) }))
	defer server.Close()
	collector := newMonitorCollector("token")
	collector.origin = server.URL
	collector.client.Timeout = 5 * time.Millisecond
	report := collector.collect()
	if report.Core.Available || report.Storage.Available {
		t.Fatal("Timed out reports must be unavailable")
	}
}
