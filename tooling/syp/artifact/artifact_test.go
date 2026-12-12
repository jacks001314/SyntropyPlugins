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
`

func TestPackIsDeterministicAndVerifiable(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ManifestName), fixtureManifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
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
	manifest := fixtureManifest + "views:\n  - {id: workbench, kind: app, entry: ui/index.html}\n"
	write(t, filepath.Join(root, ManifestName), manifest)
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	if _, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp")); err == nil {
		t.Fatal("expected missing declared UI entry rejection")
	}
}

func TestPackAllowsImplicitAgentInstructions(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ManifestName), strings.Replace(fixtureManifest, "agent: {instructions: agent.md}", "agent: {}", 1))
	write(t, filepath.Join(root, AgentInstructionsName), "# Plugin agent\n")
	write(t, filepath.Join(root, "bin", "windows-amd64", "example.exe"), "binary")
	info, err := PackDirectory(root, filepath.Join(t.TempDir(), "plugin.syp"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Manifest.Agent.Instructions != AgentInstructionsName {
		t.Fatalf("agent instructions = %q, want %q", info.Manifest.Agent.Instructions, AgentInstructionsName)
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
