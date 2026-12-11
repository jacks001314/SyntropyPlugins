package binance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCredentialsFromSecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(path, []byte(`{"apiKey":" key ","apiSecret":" secret "}`), 0o600); err != nil {
		t.Fatal(err)
	}
	credentials, err := LoadCredentials(path)
	if err != nil || credentials.APIKey != "key" || credentials.APISecret != "secret" {
		t.Fatalf("credentials: %#v, %v", credentials, err)
	}
	for _, invalid := range []string{`{}`, `{"apiKey":"sensitive-key-value"}`, `{"apiKey":"sensitive-key-value","apiSecret":"sensitive-secret-value","extra":true}`} {
		if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCredentials(path); err == nil || strings.Contains(err.Error(), "sensitive-key-value") || strings.Contains(err.Error(), "sensitive-secret-value") {
			t.Fatalf("unsafe credential error for %s: %v", invalid, err)
		}
	}
}

func TestTradingClientIsTestnetOnly(t *testing.T) {
	credentials := Credentials{APIKey: "test-key", APISecret: "test-secret"}
	client, err := NewTradingClient(TestnetBaseURL, credentials)
	if err != nil || client == nil {
		t.Fatalf("testnet client: %v", err)
	}
	for _, endpoint := range []string{ProductionBaseURL, "http://testnet.binance.vision", "https://testnet.binance.vision/other", "https://evil.example"} {
		if _, err := NewTradingClient(endpoint, credentials); err == nil {
			t.Fatalf("unsafe authenticated endpoint accepted: %s", endpoint)
		}
	}
}
