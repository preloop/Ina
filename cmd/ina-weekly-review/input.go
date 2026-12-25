package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

const weekLayout = "2006-01-02"

var (
	identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	utcStamp   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?Z$`)
)

type status string

const (
	met       status = "met"
	exception status = "exception"
	unknown   status = "unknown"
	stale     status = "stale"
)

type snapshot struct {
	service          string
	week             string
	asOf             time.Time
	artifactVerified bool
	controls         map[string]status
}

func readSnapshot(in io.Reader) (snapshot, error) {
	var result snapshot
	decoder := json.NewDecoder(in)
	fields, err := readObject(decoder, "service", "week", "as_of", "artifact_verified", "controls")
	if err != nil {
		return result, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return result, errors.New("expected exactly one JSON object")
	}
	if err := json.Unmarshal(fields["service"], &result.service); err != nil || !identifier.MatchString(result.service) {
		return result, errors.New("invalid service identifier")
	}
	if err := json.Unmarshal(fields["week"], &result.week); err != nil {
		return result, errors.New("invalid week")
	}
	week, err := time.Parse(weekLayout, result.week)
	if err != nil || week.Weekday() != time.Monday {
		return result, errors.New("week must be a Monday in YYYY-MM-DD format")
	}
	var asOf string
	if err := json.Unmarshal(fields["as_of"], &asOf); err != nil || !utcStamp.MatchString(asOf) {
		return result, errors.New("as_of must be a UTC RFC3339 timestamp ending in Z")
	}
	result.asOf, err = time.Parse(time.RFC3339, asOf)
	if err != nil {
		return result, errors.New("invalid as_of timestamp")
	}
	if err := json.Unmarshal(fields["artifact_verified"], &result.artifactVerified); err != nil {
		return result, errors.New("artifact_verified must be a boolean")
	}
	var controls []json.RawMessage
	if err := json.Unmarshal(fields["controls"], &controls); err != nil {
		return result, errors.New("controls must be an array")
	}
	result.controls = make(map[string]status, len(controls))
	for i, raw := range controls {
		id, state, err := readControl(raw)
		if err != nil {
			return result, fmt.Errorf("control at index %d: %w", i, err)
		}
		if _, exists := result.controls[id]; exists {
			return result, fmt.Errorf("duplicate control at index %d", i)
		}
		result.controls[id] = state
	}
	return result, nil
}

func readControl(raw json.RawMessage) (string, status, error) {
	fields, err := readObject(json.NewDecoder(bytes.NewReader(raw)), "id", "status")
	if err != nil {
		return "", "", err
	}
	var id string
	if err := json.Unmarshal(fields["id"], &id); err != nil || !identifier.MatchString(id) {
		return "", "", errors.New("invalid control id")
	}
	var state status
	if err := json.Unmarshal(fields["status"], &state); err != nil {
		return "", "", errors.New("invalid control status")
	}
	switch state {
	case met, exception, unknown, stale:
		return id, state, nil
	default:
		return "", "", errors.New("invalid control status")
	}
}

// readObject rejects extra keys, duplicate keys and nulls at the interface.
func readObject(decoder *json.Decoder, keys ...string) (map[string]json.RawMessage, error) {
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("expected a JSON object")
	}
	fields := make(map[string]json.RawMessage, len(keys))
	for _, key := range keys {
		fields[key] = nil
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("invalid JSON object key")
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid JSON object key")
		}
		value, allowed := fields[key]
		if !allowed || value != nil {
			return nil, errors.New("unexpected or repeated JSON object key")
		}
		if err := decoder.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return nil, errors.New("invalid or null JSON field")
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, errors.New("invalid JSON object")
	}
	for _, key := range keys {
		if fields[key] == nil {
			return nil, fmt.Errorf("missing required field %s", key)
		}
	}
	return fields, nil
}
