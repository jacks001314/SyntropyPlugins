package manifest

import (
	"strings"
	"testing"
)

const valid = `schemaVersion: syntropy.plugin/v2
id: syntropy.binance-trader
version: 0.1.0
publisher: syntropy
displayName: Binance autonomous trader
artifacts:
  windows-amd64: {entry: bin/windows-amd64/binance-trader.exe}
services:
  - id: control
    transport: jsonl
    health: {method: plugin.health}
    placement: {mode: singleton}
agent:
  instructions: agent.md
  tools:
    - {name: binance-status, method: binance.status}
views:
  - {id: workbench, kind: app, entry: ui/index.html}
secrets:
  - {name: binance, required: true}
data: {mode: node-local, singleWriter: true, schemaVersion: 1}
`

func TestParseValid(t *testing.T) {
	m, err := Parse(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "syntropy.binance-trader" || m.Agent.Instructions != "agent.md" || !m.Data.SingleWriter {
		t.Fatalf("unexpected manifest: %#v", m)
	}
}

func TestParseDefaultsAgentInstructions(t *testing.T) {
	legacy := strings.Replace(valid, "  instructions: agent.md\n", "", 1)
	m, err := Parse(strings.NewReader(legacy))
	if err != nil {
		t.Fatal(err)
	}
	if m.Agent.Instructions != "agent.md" {
		t.Fatalf("agent instructions = %q, want %q", m.Agent.Instructions, "agent.md")
	}
}

func TestParseRejectsUnknownAndUnsafeFields(t *testing.T) {
	for name, input := range map[string]string{
		"unknown":        valid + "surprise: true\n",
		"escape":         strings.Replace(valid, "bin/windows-amd64/binance-trader.exe", "../trader.exe", 1),
		"mode":           strings.Replace(valid, "singleton", "anywhere", 1),
		"view":           strings.Replace(valid, "ui/index.html", "../index.html", 1),
		"lifecycle tool": strings.Replace(valid, "binance.status", "plugin.shutdown", 1),
		"secret name":    strings.Replace(valid, "name: binance", "name: BINANCE", 1),
		"instructions":   strings.Replace(valid, "instructions: agent.md", "instructions: prompt.md", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input)); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}
