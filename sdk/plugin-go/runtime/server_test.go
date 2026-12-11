package runtime

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestReadyHealthShutdown(t *testing.T) {
	server, err := New(Metadata{PluginID: "example.health", Version: "0.1.0", InstanceID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader("{\"type\":\"request\",\"id\":\"1\",\"method\":\"plugin.health\"}\n{\"type\":\"request\",\"id\":\"2\",\"method\":\"plugin.shutdown\"}\n")
	var output bytes.Buffer
	if err := server.Serve(context.Background(), input, &output); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	for _, expected := range []string{`"type":"ready"`, `"protocolVersion":1`, `"status":"healthy"`, `"stopped":true`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %s in %s", expected, text)
		}
	}
}
