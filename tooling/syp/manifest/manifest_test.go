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
icon: assets/icon.svg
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
app:
  api:
    - {method: binance.status, description: Read status}
secrets:
  - {name: binance, required: true}
data: {mode: node-local, singleWriter: true, schemaVersion: 1}
`

func TestParseValid(t *testing.T) {
	m, err := Parse(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "syntropy.binance-trader" || m.Icon != "assets/icon.svg" || m.Agent.Instructions != "agent.md" || !m.Data.SingleWriter {
		t.Fatalf("unexpected manifest: %#v", m)
	}
}

func TestParseRejectsUnknownAndUnsafeFields(t *testing.T) {
	for name, input := range map[string]string{
		"unknown":        valid + "surprise: true\n",
		"escape":         strings.Replace(valid, "bin/windows-amd64/binance-trader.exe", "../trader.exe", 1),
		"mode":           strings.Replace(valid, "singleton", "anywhere", 1),
		"view":           strings.Replace(valid, "ui/index.html", "../index.html", 1),
		"view script":    strings.Replace(valid, "ui/index.html", "ui/client.js", 1),
		"lifecycle tool": strings.Replace(valid, "binance.status", "plugin.shutdown", 1),
		"app lifecycle":  strings.Replace(valid, "  api:\n    - {method: binance.status", "  api:\n    - {method: plugin.shutdown", 1),
		"secret name":    strings.Replace(valid, "name: binance", "name: BINANCE", 1),
		"icon escape":    strings.Replace(valid, "assets/icon.svg", "../icon.svg", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input)); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestParseAcceptsStandaloneHTMLViews(t *testing.T) {
	for _, entry := range []string{"ui/index.html", "ui/workbench.html"} {
		t.Run(entry, func(t *testing.T) {
			input := strings.Replace(valid, "ui/index.html", entry, 1)
			if _, err := Parse(strings.NewReader(input)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestParseRejectsMissingViewsAndInvalidAppAPI(t *testing.T) {
	for name, input := range map[string]string{
		"no views":         strings.Replace(valid, "views:\n  - {id: workbench, kind: app, entry: ui/index.html}\n", "", 1),
		"empty api method": strings.Replace(valid, "- {method: binance.status, description: Read status}", "- {description: Read status}", 1),
		"duplicate api":    strings.Replace(valid, "    - {method: binance.status, description: Read status}", "    - {method: binance.status, description: Read status}\n    - {method: binance.status, description: Duplicate}", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input)); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}
