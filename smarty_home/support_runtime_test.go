package main

// This adapter is only compiled into the test binary, never into the App.
import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestSingleAppRuntime(t *testing.T) {
	if os.Getenv("TEST_SINGLE_APP") != "true" {
		t.Skip("disposable HA runtime only")
	}
	gateway := os.Getenv("TEST_GATEWAY")
	if gateway != "http://host.docker.internal:3150" {
		t.Fatal("fixture gateway required")
	}
	b := newSupportBridge(supportEnrollment{HomeID: os.Getenv("TEST_HOME"), Credential: os.Getenv("TEST_CREDENTIAL")}, os.Getenv("TEST_LOCAL_TOKEN"))
	b.apiBase = "http://127.0.0.1:8124/core"
	b.websocketURL = "ws://127.0.0.1:8124/core/websocket"
	b.frontendBase = "http://127.0.0.1:8123"
	conn, _, err := websocket.Dial(context.Background(), strings.Replace(gateway, "http:", "ws:", 1)+"/connector", &websocket.DialOptions{HTTPHeader: map[string][]string{"Authorization": {"Bearer " + b.credential}}})
	if err != nil {
		t.Fatal("test gateway unavailable")
	}
	b.serveConnection(context.Background(), conn)
}
