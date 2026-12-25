package engagement

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
)

// Envelope is the repository's existing receipt layout: a pure Ed25519
// signature over the decoded payload bytes.
type Envelope struct {
	Algorithm string `json:"algorithm"`
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

// Seal signs a payload. Every payload names its own type, so a signature for
// one purpose cannot be presented for another.
func Seal(key ed25519.PrivateKey, payload []byte) Envelope {
	return Envelope{"Ed25519", payload, ed25519.Sign(key, payload)}
}

// ParseEnvelope decodes a signed file without checking the signature.
func ParseEnvelope(data []byte) (Envelope, error) {
	var e Envelope
	if err := DecodeFile(data, &e); err != nil || e.Algorithm != "Ed25519" ||
		len(e.Payload) == 0 || len(e.Payload) > MaxInputBytes || len(e.Signature) != ed25519.SignatureSize {
		return Envelope{}, errors.New("expected a signed Ed25519 statement; an unsigned one is not an approval")
	}
	return e, nil
}

// Open checks the signature against a recorded key and then strictly decodes
// the payload.
func (e Envelope) Open(publicKey string, target any) error {
	key := DecodeKey(publicKey)
	if key == nil || e.Algorithm != "Ed25519" || len(e.Signature) != ed25519.SignatureSize ||
		!ed25519.Verify(key, e.Payload, e.Signature) {
		return errors.New("signature does not match the key in the engagement record")
	}
	return DecodeStatement(e.Payload, target)
}

// DecodeStatement strictly decodes an unsigned statement.
func DecodeStatement(payload []byte, target any) error {
	if !decodeCanonical(payload, target) {
		return errors.New("statement is not in the documented form")
	}
	return nil
}

// DecodeKey reads the base64 body of an Ed25519 PKIX public key.
func DecodeKey(s string) ed25519.PublicKey {
	der, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		return nil
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil
	}
	key, _ := parsed.(ed25519.PublicKey)
	return key
}

// EncodeKey writes the form DecodeKey reads.
func EncodeKey(key ed25519.PublicKey) string {
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(der)
}

// ParsePrivateKey reads one unencrypted PKCS#8 PEM block, as the other Ina
// signing commands do.
func ParsePrivateKey(data []byte) (ed25519.PrivateKey, error) {
	invalid := errors.New("expected a single Ed25519 PKCS#8 PEM private key")
	data = bytes.TrimSpace(data)
	marker := []byte("-----BEGIN ")
	if !bytes.HasPrefix(data, marker) || bytes.Count(data, marker) != 1 {
		return nil, invalid
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, invalid
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, invalid
	}
	return key, nil
}

// Fingerprint is a short label for comparing keys or files over a second channel.
func Fingerprint(data []byte) string { return Digest(data)[:16] }

// KeyFingerprint labels a recorded public key by its DER bytes.
func KeyFingerprint(s string) string {
	der, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "unknown"
	}
	return Fingerprint(der)
}

// Digest is a lowercase SHA-256 digest.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func canonical(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err) // Only fixed struct types reach this function.
	}
	return data
}

// Canonical returns the single accepted encoding of a statement.
func Canonical(value any) []byte { return canonical(value) }
