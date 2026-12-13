package service

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestDefaultVersionMatchesManifest(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "syntropy.plugin.yaml")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^version:\s*([^\s#]+)\s*$`).FindStringSubmatch(string(manifest))
	if len(match) != 2 {
		t.Fatalf("manifest version not found in %s", manifestPath)
	}
	if DefaultVersion != match[1] {
		t.Fatalf("default runtime version %q does not match manifest version %q", DefaultVersion, match[1])
	}
}

func TestRuntimeVersionUsesSupervisorEnvironment(t *testing.T) {
	if got := runtimeVersion(" 0.2.4 "); got != "0.2.4" {
		t.Fatalf("supervisor version override = %q, want 0.2.4", got)
	}
	if got := runtimeVersion("   "); got != DefaultVersion {
		t.Fatalf("blank version fallback = %q, want %q", got, DefaultVersion)
	}
}
