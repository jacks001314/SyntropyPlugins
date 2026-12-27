package signature

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jacks001314/SyntropyPlugins/tooling/syp/artifact"
)

func TestSignVerifyAndRejectTampering(t *testing.T) {
	archive := fixtureArchive(t)
	privateKey, publicKey, keyID, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := SignFile(archive, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.KeyID != keyID {
		t.Fatalf("key ids differ: %s != %s", envelope.KeyID, keyID)
	}
	encoded, err := Encode(envelope)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyFile(archive, encoded, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	if verified.Artifact.Manifest.ID != "example.signed" {
		t.Fatalf("unexpected artifact: %#v", verified.Artifact.Manifest)
	}

	tampered := envelope
	tampered.Publisher = "attacker"
	tamperedBytes, _ := json.Marshal(tampered)
	if _, err := VerifyFile(archive, tamperedBytes, publicKey); err == nil {
		t.Fatal("expected tampered envelope rejection")
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 1
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyFile(archive, encoded, publicKey); err == nil {
		t.Fatal("expected tampered artifact rejection")
	}
}

func TestRejectsWrongKeyAndUnknownEnvelopeField(t *testing.T) {
	archive := fixtureArchive(t)
	privateKey, public, _, _ := GenerateKeyPair()
	_, otherPublic, _, _ := GenerateKeyPair()
	envelope, err := SignFile(archive, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := Encode(envelope)
	if _, err := VerifyFile(archive, encoded, otherPublic); err == nil {
		t.Fatal("expected wrong key rejection")
	}
	var raw map[string]any
	_ = json.Unmarshal(encoded, &raw)
	raw["unexpected"] = true
	unknown, _ := json.Marshal(raw)
	if _, err := VerifyFile(archive, unknown, public); err == nil {
		t.Fatal("expected unknown field rejection")
	}
	if _, err := VerifyFile(archive, append(encoded, []byte(`{}`)...), public); err == nil {
		t.Fatal("expected trailing JSON value rejection")
	}
}

func fixtureArchive(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	manifest := `schemaVersion: syntropy.plugin/v2
id: example.signed
version: 0.1.0
publisher: syntropy
displayName: Signed example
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
	if err := os.MkdirAll(filepath.Join(root, "bin", "windows-amd64"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, artifact.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, artifact.AgentInstructionsName), []byte("# Signed plugin agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "windows-amd64", "example.exe"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ui", "index.html"), []byte("<!doctype html><html><body></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "plugin.syp")
	if _, err := artifact.PackDirectory(root, archive); err != nil {
		t.Fatal(err)
	}
	return archive
}
