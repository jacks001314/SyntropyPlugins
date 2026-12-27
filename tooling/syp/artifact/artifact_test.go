package artifact

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureManifest = `schemaVersion: syntropy.plugin/v2
id: example.health
version: 0.1.0
publisher: syntropy
displayName: Health example
artifacts:
  windows-amd64: {entry: bin/windows-amd64/example.exe}
services:
  - id: control
    transport: jsonl
    health: {method: plugin.health}
    placement: {mode: singleton}
agent: {instructions: agent.md}
views:
  - {id: workbench, kind: app, entry: ui/index.html}
`

func TestPackIsDeterministicAndVerifiable(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ManifestName), fixtureManifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "ui", "index.html"), "<!doctype html><html><body></body></html>")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	one := filepath.Join(t.TempDir(), "one.syp")
	two := filepath.Join(t.TempDir(), "two.syp")
	first, err := PackDirectory(root, one)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PackDirectory(root, two)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("digests differ: %s != %s", first.Digest, second.Digest)
	}
	a, _ := os.ReadFile(one)
	b, _ := os.ReadFile(two)
	if !bytes.Equal(a, b) {
		t.Fatal("archives are not byte-identical")
	}
}

func TestVerifyRejectsUnsafeAndDuplicatePaths(t *testing.T) {
	for name, entries := range map[string][]string{
		"escape":         {ManifestName, AgentInstructionsName, "../escape", "bin/windows-amd64/example.exe"},
		"case collision": {ManifestName, AgentInstructionsName, "A.txt", "a.txt", "bin/windows-amd64/example.exe"},
	} {
		t.Run(name, func(t *testing.T) {
			var data bytes.Buffer
			zw := zip.NewWriter(&data)
			for _, entry := range entries {
				w, err := zw.Create(entry)
				if err != nil {
					t.Fatal(err)
				}
				if entry == ManifestName {
					_, _ = w.Write([]byte(fixtureManifest))
				} else {
					_, _ = w.Write([]byte("x"))
				}
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := VerifyBytes(data.Bytes()); err == nil {
				t.Fatal("expected verification failure")
			}
		})
	}
}

func TestExtractVerifiedArchive(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ManifestName), fixtureManifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "ui", "index.html"), "<!doctype html><html><body></body></html>")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	archive := filepath.Join(t.TempDir(), "plugin.syp")
	packed, err := PackDirectory(root, archive)
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "extracted")
	extracted, err := ExtractFile(archive, destination)
	if err != nil {
		t.Fatal(err)
	}
	if extracted.Digest != packed.Digest {
		t.Fatalf("digest changed: %s != %s", extracted.Digest, packed.Digest)
	}
	content, err := os.ReadFile(filepath.Join(destination, "bin", "windows-amd64", "example.exe"))
	if err != nil || string(content) != "binary" {
		t.Fatalf("unexpected extracted content %q: %v", content, err)
	}
	if _, err := ExtractFile(archive, destination); err == nil {
		t.Fatal("expected non-empty destination to be rejected")
	}
}

func TestVerifyRequiresDeclaredViewEntry(t *testing.T) {
	root := t.TempDir()
	manifest := strings.Replace(fixtureManifest, "ui/index.html", "ui/missing.html", 1)
	write(t, filepath.Join(root, ManifestName), manifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "ui", "index.html"), "<!doctype html><html><body></body></html>")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	if _, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp")); err == nil {
		t.Fatal("expected missing declared UI entry rejection")
	}
}

func TestVerifyReadsDeclaredIcon(t *testing.T) {
	root := t.TempDir()
	manifest := strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: assets/icon.svg\nagent: {instructions: agent.md}", 1)
	write(t, filepath.Join(root, ManifestName), manifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "ui", "index.html"), "<!doctype html><html><body></body></html>")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	icon := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="8"/></svg>`
	write(t, filepath.Join(root, "assets", "icon.svg"), icon)
	info, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Icon.ContentType != IconContentTypeSVG || info.Icon.SHA256 == "" || string(info.Icon.Data) != icon {
		t.Fatalf("icon = %#v", info.Icon)
	}
}

func TestVerifyRejectsInvalidDeclaredIcon(t *testing.T) {
	tests := map[string]struct {
		manifest string
		name     string
		data     []byte
	}{
		"missing": {
			manifest: strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: icon.svg\nagent: {instructions: agent.md}", 1),
		},
		"extension": {
			manifest: strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: icon.txt\nagent: {instructions: agent.md}", 1),
			name:     "icon.txt",
			data:     []byte("\x89PNG\r\n\x1a\n"),
		},
		"signature": {
			manifest: strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: icon.png\nagent: {instructions: agent.md}", 1),
			name:     "icon.png",
			data:     []byte("not a png"),
		},
		"svg root": {
			manifest: strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: icon.svg\nagent: {instructions: agent.md}", 1),
			name:     "icon.svg",
			data:     []byte(`<html></html>`),
		},
		"size": {
			manifest: strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "icon: icon.svg\nagent: {instructions: agent.md}", 1),
			name:     "icon.svg",
			data:     []byte(strings.Repeat("x", MaxIconSize+1)),
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, ManifestName), test.manifest)
			write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
			write(t, filepath.Join(root, "ui", "index.html"), "<!doctype html><html><body></body></html>")
			write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
			if test.name != "" {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, test.name)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, test.name), test.data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp")); err == nil {
				t.Fatal("invalid icon was accepted")
			}
		})
	}
}

func TestReadIconRecognizesSupportedFormats(t *testing.T) {
	tests := map[string]struct {
		name string
		data []byte
		want string
	}{
		"png":  {name: "icon.png", data: []byte("\x89PNG\r\n\x1a\n"), want: IconContentTypePNG},
		"webp": {name: "icon.webp", data: []byte("RIFF\x04\x00\x00\x00WEBP"), want: IconContentTypeWebP},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			icon, err := readIcon(test.name, test.data)
			if err != nil || icon.ContentType != test.want || len(icon.Data) != len(test.data) || icon.SHA256 == "" {
				t.Fatalf("icon = %#v, %v", icon, err)
			}
		})
	}
}

func TestVerifyRequiresAgentInstructions(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ManifestName), fixtureManifest)
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	if _, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp")); err == nil {
		t.Fatal("expected missing agent.md rejection")
	}
}

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o755); err != nil {
		t.Fatal(err)
	}
}
