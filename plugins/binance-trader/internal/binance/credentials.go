package binance

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

// Credentials are read from a Node-projected secret file. Their values must
// never be placed in the plugin manifest, process arguments, environment, or
// protocol responses.
type Credentials struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

func LoadCredentials(path string) (Credentials, error) {
	if strings.TrimSpace(path) == "" {
		return Credentials{}, errors.New("Binance credential file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Credentials{}, err
	}
	var credentials Credentials
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&credentials); err != nil {
		return Credentials{}, errors.New("invalid Binance credential file")
	}
	credentials.APIKey = strings.TrimSpace(credentials.APIKey)
	credentials.APISecret = strings.TrimSpace(credentials.APISecret)
	if credentials.APIKey == "" || credentials.APISecret == "" {
		return Credentials{}, errors.New("Binance API key and secret are required")
	}
	return credentials, nil
}
