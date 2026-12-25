// Package assurance publishes signed, point-in-time control run records.
package assurance

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"html/template"
	"os"
	"path/filepath"

	"ina.sh/ina/internal/buyer"
)

//go:embed index.html
var pageHTML string

//go:embed assurance.css
var stylesheet []byte

var pageTemplate = template.Must(template.New("assurance").Parse(pageHTML))

// Publish writes an approved run and its signature to a new or empty directory.
// It installs all files together and leaves any existing bundle in place.
func Publish(input, out, keyPath string, approved bool) error {
	if !approved {
		return errors.New("publication requires -publish")
	}
	if input == "" || out == "" || keyPath == "" {
		return errors.New("-input, -out, and -key are required")
	}
	payload, err := os.ReadFile(input)
	if err != nil {
		return errors.New("could not read input")
	}
	report, err := parseRun(payload)
	if err != nil {
		return err
	}
	key, err := readKey(keyPath)
	if err != nil {
		return err
	}

	questions, css, err := buyer.Hosted(payload)
	if err != nil {
		return errors.New("could not render buyer questions")
	}
	var html bytes.Buffer
	if err := pageTemplate.Execute(&html, buildReport(report)); err != nil {
		return errors.New("could not render assurance report")
	}

	out, err = filepath.Abs(out)
	if err != nil {
		return errors.New("invalid output directory")
	}
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return errors.New("could not create output parent directory")
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return errors.New("could not open output parent directory")
	}
	defer root.Close()
	stage, err := os.MkdirTemp(parent, ".assurance-")
	if err != nil {
		return errors.New("could not stage assurance artifacts")
	}
	defer os.RemoveAll(stage)
	for name, content := range map[string][]byte{
		"index.html":     html.Bytes(),
		"questions.html": questions,
		"questions.css":  css,
		"assurance.css":  stylesheet,
		"run.json":       payload,
		"run.sig":        ed25519.Sign(key, payload),
	} {
		path := filepath.Join(stage, name)
		if err := os.WriteFile(path, content, 0644); err != nil {
			return errors.New("could not write assurance artifacts")
		}
		if err := os.Chmod(path, 0644); err != nil {
			return errors.New("could not set assurance artifact permissions")
		}
	}
	if err := os.Chmod(stage, 0755); err != nil {
		return errors.New("could not set assurance directory permissions")
	}
	if err := root.Rename(filepath.Base(stage), filepath.Base(out)); err != nil {
		return errors.New("could not install assurance artifacts; output directory must be new or empty")
	}
	return nil
}

func readKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("could not read signing key")
	}
	data = bytes.TrimSpace(data)
	marker := []byte("-----BEGIN ")
	if !bytes.HasPrefix(data, marker) || bytes.Count(data, marker) != 1 {
		return nil, errors.New("expected a single PKCS8 PEM private key")
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("expected a single PKCS8 PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("expected an Ed25519 signing key")
	}
	return key, nil
}
