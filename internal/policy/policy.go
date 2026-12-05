// Package policy defines the deliberately closed configuration of the first lab.
package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

type Config struct {
	Schema     int    `json:"schema"`
	Mode       string `json:"mode"`
	Automation bool   `json:"automation"`
	Remote     bool   `json:"remote"`
}

func Default() Config { return Config{Schema: 1, Mode: "synthetic_only"} }

// Parse rejects missing, duplicate, unknown, null or trailing fields. This lab
// never accepts authorization to touch existing repositories or remotes.
func Parse(data []byte) (Config, error) {
	var c Config
	invalid := errors.New("invalid or unauthorized lab policy")
	if len(data) > 4096 {
		return c, invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return c, invalid
	}
	seen := map[string]bool{}
	for d.More() {
		t, e = d.Token()
		if e != nil {
			return c, invalid
		}
		k, ok := t.(string)
		if !ok || seen[k] {
			return c, invalid
		}
		seen[k] = true
		var raw json.RawMessage
		if d.Decode(&raw) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return c, invalid
		}
		switch k {
		case "schema":
			e = json.Unmarshal(raw, &c.Schema)
		case "mode":
			e = json.Unmarshal(raw, &c.Mode)
		case "automation":
			e = json.Unmarshal(raw, &c.Automation)
		case "remote":
			e = json.Unmarshal(raw, &c.Remote)
		default:
			return c, invalid
		}
		if e != nil {
			return c, invalid
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') || len(seen) != 4 {
		return c, invalid
	}
	if _, e = d.Token(); e != io.EOF {
		return c, invalid
	}
	if c != Default() {
		return c, invalid
	}
	return c, nil
}
