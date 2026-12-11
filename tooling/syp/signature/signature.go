// Package signature signs and verifies immutable Syntropy plugin artifacts.
package signature

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jacks001314/SyntropyPlugins/tooling/syp/artifact"
)

const (
	EnvelopeVersion = 1
	Algorithm       = "Ed25519"
)

type Envelope struct {
	Version   int    `json:"version"`
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"keyId"`
	Digest    string `json:"digest"`
	PluginID  string `json:"pluginId"`
	VersionID string `json:"pluginVersion"`
	Publisher string `json:"publisher"`
	Signature string `json:"signature"`
}

type Verified struct {
	Envelope Envelope
	Artifact artifact.Info
}

func GenerateKeyPair() (privatePEM, publicPEM []byte, keyID string, err error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, "", err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return nil, nil, "", err
	}
	publicDER, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return nil, nil, "", err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}),
		KeyID(publicKey), nil
}

func KeyID(publicKey ed25519.PublicKey) string {
	digest := sha256.Sum256(publicKey)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func SignFile(artifactPath string, privateKeyPEM []byte) (Envelope, error) {
	info, err := artifact.VerifyFile(artifactPath)
	if err != nil {
		return Envelope{}, err
	}
	privateKey, err := parsePrivateKey(privateKeyPEM)
	if err != nil {
		return Envelope{}, err
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	envelope := Envelope{
		Version: EnvelopeVersion, Algorithm: Algorithm, KeyID: KeyID(publicKey),
		Digest: info.Digest, PluginID: info.Manifest.ID, VersionID: info.Manifest.Version,
		Publisher: info.Manifest.Publisher,
	}
	envelope.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, payload(envelope)))
	return envelope, nil
}

func VerifyFile(artifactPath string, encodedEnvelope, publicKeyPEM []byte) (Verified, error) {
	var envelope Envelope
	decoder := json.NewDecoder(bytes.NewReader(encodedEnvelope))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return Verified{}, fmt.Errorf("decode signature envelope: %w", err)
	}
	if decoder.More() {
		return Verified{}, errors.New("decode signature envelope: trailing JSON value")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err == nil {
		return Verified{}, errors.New("decode signature envelope: trailing JSON value")
	} else if !errors.Is(err, io.EOF) {
		return Verified{}, fmt.Errorf("decode signature envelope: %w", err)
	}
	if envelope.Version != EnvelopeVersion || envelope.Algorithm != Algorithm {
		return Verified{}, errors.New("unsupported plugin signature envelope")
	}
	publicKey, err := parsePublicKey(publicKeyPEM)
	if err != nil {
		return Verified{}, err
	}
	if envelope.KeyID != KeyID(publicKey) {
		return Verified{}, errors.New("plugin signature key id mismatch")
	}
	signatureBytes, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil {
		return Verified{}, errors.New("plugin signature is not valid base64")
	}
	if !ed25519.Verify(publicKey, payload(envelope), signatureBytes) {
		return Verified{}, errors.New("plugin signature verification failed")
	}
	info, err := artifact.VerifyFile(artifactPath)
	if err != nil {
		return Verified{}, err
	}
	if envelope.Digest != info.Digest || envelope.PluginID != info.Manifest.ID || envelope.VersionID != info.Manifest.Version || envelope.Publisher != info.Manifest.Publisher {
		return Verified{}, errors.New("plugin signature identity does not match artifact")
	}
	return Verified{Envelope: envelope, Artifact: info}, nil
}

func Encode(envelope Envelope) ([]byte, error) {
	encoded, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func WritePrivateKey(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func WritePublicKey(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

func payload(envelope Envelope) []byte {
	return []byte(strings.Join([]string{
		"syntropy-plugin-signature-v1", envelope.Algorithm, envelope.KeyID,
		envelope.Digest, envelope.PluginID, envelope.VersionID, envelope.Publisher,
	}, "\n") + "\n")
}

func parsePrivateKey(data []byte) (ed25519.PrivateKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || len(strings.TrimSpace(string(rest))) != 0 || block.Type != "PRIVATE KEY" {
		return nil, errors.New("expected one PKCS#8 PRIVATE KEY PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not Ed25519")
	}
	return key, nil
}

func parsePublicKey(data []byte) (ed25519.PublicKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || len(strings.TrimSpace(string(rest))) != 0 || block.Type != "PUBLIC KEY" {
		return nil, errors.New("expected one PUBLIC KEY PEM block")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("public key is not Ed25519")
	}
	return key, nil
}
