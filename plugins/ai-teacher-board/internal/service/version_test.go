package service

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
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

// TestManifestAppAPIMethodsAreRegistered guards against the class of bug where
// a method is declared in syntropy.plugin.yaml (app.api) and handled in the
// switch, but missing from the registered methods slice, so the gateway
// returns "method not found".
func TestManifestAppAPIMethodsAreRegistered(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "syntropy.plugin.yaml")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	start := strings.Index(text, "\napp:\n")
	if start < 0 {
		t.Fatal("app section not found")
	}
	rest := text[start+len("\napp:\n"):]
	if end := strings.Index(rest, "\nviews:\n"); end >= 0 {
		rest = rest[:end]
	}
	appMethods := regexp.MustCompile(`method:\s*(teacher\.[a-z0-9_]+)`).FindAllStringSubmatch(rest, -1)
	if len(appMethods) == 0 {
		t.Fatal("app.api has no methods")
	}
	registered := map[string]struct{}{}
	for _, m := range methods {
		registered[m] = struct{}{}
	}
	var missing []string
	for _, match := range appMethods {
		if _, ok := registered[match[1]]; !ok {
			missing = append(missing, match[1])
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("app.api methods missing from service methods slice: %v", missing)
	}
}
