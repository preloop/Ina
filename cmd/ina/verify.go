package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const maxReceiptPayload = 64 << 10

var (
	publicRepo     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$`)
	publicRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

func verify(args []string, out io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(out, "Usage: ina verify RECEIPT PUBLIC_KEY")
		return 2
	}
	keyData, err := readInput(args[1], 4096)
	if err != nil {
		fmt.Fprintln(out, "Public key must be a readable local PEM file.")
		return 2
	}
	key := parsePublicKey(keyData)
	if key == nil {
		fmt.Fprintln(out, "Expected one Ed25519 PKIX PUBLIC KEY PEM block.")
		return 2
	}
	data, err := readInput(args[0], 128<<10)
	var fields map[string]json.RawMessage
	var algorithm string
	var payload, signature []byte
	if err != nil || !decodeInput(data, &fields) || len(fields) != 3 ||
		json.Unmarshal(fields["algorithm"], &algorithm) != nil || algorithm != "Ed25519" ||
		json.Unmarshal(fields["payload"], &payload) != nil || len(payload) == 0 || len(payload) > maxReceiptPayload ||
		json.Unmarshal(fields["signature"], &signature) != nil || len(signature) != ed25519.SignatureSize {
		fmt.Fprintln(out, "Expected a local Ed25519 receipt with base64 payload and signature.")
		return 2
	}
	if !ed25519.Verify(key, payload, signature) {
		fmt.Fprintln(out, "Receipt signature invalid for the supplied key.")
		return 1
	}
	var hosted struct {
		Repo, Revision, Branch, Checked string
		Checks                          []struct{ ID, Status string }
	}
	if !decodeInput(payload, &hosted) || !publicRepo.MatchString(hosted.Repo) ||
		!publicRevision.MatchString(hosted.Revision) || len(hosted.Branch) == 0 || len(hosted.Branch) > 255 ||
		len(hosted.Checks) == 0 || len(hosted.Checks) > 128 {
		fmt.Fprintln(out, "Signed payload is not a supported hosted report.")
		return 2
	}
	checked, err := time.Parse(time.RFC3339, hosted.Checked)
	if err != nil || !strings.HasSuffix(hosted.Checked, "Z") {
		fmt.Fprintln(out, "Signed report has an invalid check time.")
		return 2
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, check := range hosted.Checks {
		if check.ID == "" || seen[check.ID] || check.Status != "pass" && check.Status != "fail" && check.Status != "unknown" {
			fmt.Fprintln(out, "Signed report contains an invalid check.")
			return 2
		}
		seen[check.ID] = true
		counts[check.Status]++
	}
	fmt.Fprintln(out, "Receipt signature valid for the supplied key.")
	fmt.Fprintf(out, "%s @ %s | branch %+q | checked %s | pass %d | fail %d | unknown %d\n",
		hosted.Repo, hosted.Revision, hosted.Branch, checked.UTC().Format(time.RFC3339Nano), counts["pass"], counts["fail"], counts["unknown"])
	fmt.Fprintf(out, "Payload SHA-256 %x\n", sha256.Sum256(payload))
	fmt.Fprintln(out, "Check the key's provenance and report freshness separately.")
	return 0
}

func parsePublicKey(data []byte) ed25519.PublicKey {
	data = bytes.TrimSpace(data)
	header := []byte("-----BEGIN PUBLIC KEY-----")
	if !bytes.HasPrefix(data, header) || bytes.Count(data, []byte("-----BEGIN ")) != 1 {
		return nil
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil
	}
	key, _ := parsed.(ed25519.PublicKey)
	return key
}
