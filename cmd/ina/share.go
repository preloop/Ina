package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ina.sh/ina/internal/review"
)

const sharesURL = "https://ina.sh/api/v1/shares"

type shareReceipt struct {
	URL   string `json:"url"`
	Badge string `json:"badge"`
	Token string `json:"delete_token"`
}

var reportURL = regexp.MustCompile(`^https://ina\.sh/r/([A-Za-z0-9_-]{1,128})$`)
var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func (w *wizard) yes(question string) bool {
	answer := w.ask(question + " [y/N]: ")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func (w *wizard) offerShare(dir string, r review.Record) bool {
	if !w.yes("Prepare a share for " + r.Repo + "?") {
		return true
	}
	fmt.Fprintln(w.out, "This is an unverified self-report. "+
		"Anyone with the bearer link can read it for 30 days.")
	listed := w.yes("Also list this report publicly so anyone can find it?")
	body, err := json.Marshal(struct {
		Record review.Record `json:"record"`
		Listed bool          `json:"listed"`
	}{r, listed})
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(w.out, "Exact POST to %s\n%s\n", sharesURL, body)
	if err != nil {
		return false
	}
	if !w.yes("Send this exact report?") {
		return true
	}

	path := filepath.Join(dir, "delete_token")
	token, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintln(w.out, "Cannot store deletion token. Nothing sent.")
		return false
	}
	receipt, ok := postShare(w.transport, body)
	if !ok {
		token.Close()
		os.Remove(path)
		fmt.Fprintln(w.out, "Share unconfirmed. A report may exist for 30 days.")
		return false
	}
	_, err = token.WriteString(receipt.Token)
	closeErr := token.Close()
	fmt.Fprintf(w.out, "Report: %s\n", receipt.URL)
	fmt.Fprintln(w.out, "Embedding this badge exposes the link. Use only where HTML privacy attributes are preserved.")
	fmt.Fprintf(w.out, `<a href="%s" rel="noreferrer"><img src="%s" referrerpolicy="no-referrer" alt="Unverified Ina review"></a>`+"\n",
		receipt.URL, receipt.Badge)
	if err != nil || closeErr != nil {
		fmt.Fprintln(w.out, "Shared for 30 days. Saving the deletion token failed.")
		return false
	}
	id := strings.TrimPrefix(receipt.URL, "https://ina.sh/r/")
	fmt.Fprintf(w.out, "Revoke with DELETE %s/%s and Authorization: Bearer <token>. "+
		"Read the token from %q. Keep it private.\n", sharesURL, id, path)
	return true
}

func postShare(transport http.RoundTripper, body []byte) (shareReceipt, bool) {
	client := http.Client{
		Transport: transport, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Post(sharesURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return shareReceipt{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return shareReceipt{}, false
	}
	const limit = 8192
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var receipt shareReceipt
	if err != nil || len(data) > limit || !decodeInput(data, &receipt) ||
		!reportURL.MatchString(receipt.URL) || receipt.Badge != receipt.URL+"/badge.svg" ||
		!bearerToken.MatchString(receipt.Token) {
		return shareReceipt{}, false
	}
	return receipt, true
}
