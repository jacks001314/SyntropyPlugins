package authorization

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadsOnlyValidTestnetGrant(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	path := filepath.Join(t.TempDir(), "grant.json")
	valid := `{"environment":"spot-testnet","accountId":"test-account","allowedSymbols":["btcusdt"],"maxOrderUsd":100,"maxPositionUsd":250,"maxDailyLossUsd":50,"expiresAt":"1970-01-01T00:03:20Z"}`
	if err := os.WriteFile(path, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	grant, err := Load(path, now)
	if err != nil {
		t.Fatal(err)
	}
	if grant.AllowedSymbols[0] != "BTCUSDT" || grant.MaxOrderUSD != 100 {
		t.Fatalf("grant: %#v", grant)
	}
	for name, value := range map[string]string{"production": stringsReplace(valid, "spot-testnet", "production"), "expired": stringsReplace(valid, "00:03:20Z", "00:01:00Z"), "unknown": valid[:len(valid)-1] + `,"extra":true}`} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path, now); err == nil {
				t.Fatal("unsafe authorization accepted")
			}
		})
	}
}

func stringsReplace(value, old, new string) string {
	for i := 0; i+len(old) <= len(value); i++ {
		if value[i:i+len(old)] == old {
			return value[:i] + new + value[i+len(old):]
		}
	}
	return value
}
