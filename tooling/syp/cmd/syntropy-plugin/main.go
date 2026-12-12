package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/jacks001314/SyntropyPlugins/tooling/syp/artifact"
	pluginsignature "github.com/jacks001314/SyntropyPlugins/tooling/syp/signature"
)

func main() {
	if len(os.Args) < 2 {
		fatal("usage: syntropy-plugin <pack|verify|keygen|sign|verify-signature> [options]")
	}
	var info artifact.Info
	var err error
	switch os.Args[1] {
	case "pack":
		flags := flag.NewFlagSet("pack", flag.ExitOnError)
		source := flags.String("source", "", "plugin source directory")
		output := flags.String("output", "", "output .syp file")
		_ = flags.Parse(os.Args[2:])
		if *source == "" || *output == "" {
			fatal("pack requires --source and --output")
		}
		info, err = artifact.PackDirectory(*source, *output)
	case "verify":
		flags := flag.NewFlagSet("verify", flag.ExitOnError)
		input := flags.String("input", "", "input .syp file")
		_ = flags.Parse(os.Args[2:])
		if *input == "" {
			fatal("verify requires --input")
		}
		info, err = artifact.VerifyFile(*input)
	case "keygen":
		flags := flag.NewFlagSet("keygen", flag.ExitOnError)
		privatePath := flags.String("private", "", "output PKCS#8 private key PEM")
		publicPath := flags.String("public", "", "output public key PEM")
		_ = flags.Parse(os.Args[2:])
		if *privatePath == "" || *publicPath == "" {
			fatal("keygen requires --private and --public")
		}
		privateKey, publicKey, keyID, keyErr := pluginsignature.GenerateKeyPair()
		if keyErr != nil {
			fatal(keyErr.Error())
		}
		if keyErr = pluginsignature.WritePrivateKey(*privatePath, privateKey); keyErr != nil {
			fatal(keyErr.Error())
		}
		if keyErr = pluginsignature.WritePublicKey(*publicPath, publicKey); keyErr != nil {
			fatal(keyErr.Error())
		}
		fmt.Println(keyID)
		return
	case "sign":
		flags := flag.NewFlagSet("sign", flag.ExitOnError)
		input := flags.String("input", "", "input .syp file")
		keyPath := flags.String("key", "", "PKCS#8 private key PEM")
		output := flags.String("output", "", "output signature JSON")
		_ = flags.Parse(os.Args[2:])
		if *input == "" || *keyPath == "" || *output == "" {
			fatal("sign requires --input, --key and --output")
		}
		key, readErr := os.ReadFile(*keyPath)
		if readErr != nil {
			fatal(readErr.Error())
		}
		envelope, signErr := pluginsignature.SignFile(*input, key)
		if signErr != nil {
			fatal(signErr.Error())
		}
		encoded, encodeErr := pluginsignature.Encode(envelope)
		if encodeErr != nil {
			fatal(encodeErr.Error())
		}
		if writeErr := os.WriteFile(*output, encoded, 0o644); writeErr != nil {
			fatal(writeErr.Error())
		}
		fmt.Println(envelope.KeyID)
		return
	case "verify-signature":
		flags := flag.NewFlagSet("verify-signature", flag.ExitOnError)
		input := flags.String("input", "", "input .syp file")
		signaturePath := flags.String("signature", "", "signature JSON")
		keyPath := flags.String("key", "", "public key PEM")
		_ = flags.Parse(os.Args[2:])
		if *input == "" || *signaturePath == "" || *keyPath == "" {
			fatal("verify-signature requires --input, --signature and --key")
		}
		envelope, readErr := os.ReadFile(*signaturePath)
		if readErr != nil {
			fatal(readErr.Error())
		}
		key, readErr := os.ReadFile(*keyPath)
		if readErr != nil {
			fatal(readErr.Error())
		}
		verified, verifyErr := pluginsignature.VerifyFile(*input, envelope, key)
		if verifyErr != nil {
			fatal(verifyErr.Error())
		}
		info = verified.Artifact
	default:
		fatal("unknown command " + os.Args[1])
	}
	if err != nil {
		fatal(err.Error())
	}
	encoded, err := json.MarshalIndent(map[string]any{"digest": info.Digest, "files": info.Files, "bytes": info.Bytes, "id": info.Manifest.ID, "version": info.Manifest.Version}, "", "  ")
	if err != nil {
		fatal(err.Error())
	}
	fmt.Println(string(encoded))
}

func fatal(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
