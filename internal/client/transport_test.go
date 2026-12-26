package client

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oliverames/ames-unifi-mcp/internal/config"
)

func TestCloudCertificatesAreCheckedWhenControllerChecksAreOff(t *testing.T) {
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	c, err := New(&config.Config{Host: server.URL, APIKey: "test-key", Site: "default"})
	if err != nil {
		t.Fatal(err)
	}
	split := c.httpClient.Transport.(*splitTransport)
	split.cloud.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}

	if _, err := c.DoRaw(context.Background(), http.MethodGet, server.URL+"/v1/info", nil); err != nil {
		t.Fatalf("self-signed controller refused: %v", err)
	}
	if _, err := c.DoRaw(context.Background(), http.MethodGet, c.cfg.CloudBaseURL()+"/v1/hosts", nil); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("expected a certificate error from the Cloud API, got %v", err)
	}
	if requests != 1 {
		t.Fatalf("server saw %d requests, want 1", requests)
	}
}
