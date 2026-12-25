package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"
)

// readInput accepts bounded local files and avoids blocking on special files.
func readInput(path string, limit int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, os.ErrInvalid
	}
	return data, nil
}

func decodeInput(data []byte, target any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return utf8.Valid(data) && uniqueJSON(decoder, 0) && json.Unmarshal(data, target) == nil
}

// Go's struct decoder folds field names and otherwise accepts duplicate keys.
func uniqueJSON(decoder *json.Decoder, depth int) bool {
	if depth > 32 {
		return false
	}
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return false
			}
			name := key.(string)
			for _, char := range name {
				if char > 127 {
					return false
				}
			}
			name = strings.ToUpper(name)
			if seen[name] || !uniqueJSON(decoder, depth+1) {
				return false
			}
			seen[name] = true
		}
		token, err = decoder.Token()
		return err == nil && token == json.Delim('}')
	case json.Delim('['):
		for decoder.More() {
			if !uniqueJSON(decoder, depth+1) {
				return false
			}
		}
		token, err = decoder.Token()
		return err == nil && token == json.Delim(']')
	}
	return true
}
