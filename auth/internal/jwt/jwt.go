// Package jwt holds the JWT parsing the token providers share (custom, oidc): exact member names,
// no duplicates, one base64 encoding.
package jwt

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"
)

// B64 is the one encoding a token part may use: no malleable signatures.
var B64 = base64.RawURLEncoding.Strict()

// Fields decodes a token part into its members by exact name (encoding/json would match "ALG" to
// alg). Duplicate names are refused.
func Fields(part string) (map[string]json.RawMessage, error) {
	b, err := B64.DecodeString(part)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		name := t.(string)
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("duplicate %q", name)
		}
		out[name] = v
	}
	if _, err := dec.Token(); err != nil || dec.More() {
		return nil, errors.New("trailing data")
	}
	return out, nil
}

// Str is a JSON string member, or "" when it's missing or not a string.
func Str(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// Date reads a NumericDate within a sane range (years 1970..5138).
func Date(v json.RawMessage) (time.Time, bool) {
	f, err := strconv.ParseFloat(string(v), 64)
	if v == nil || err != nil || f <= 0 || f >= 1e11 {
		return time.Time{}, false
	}
	return time.Unix(int64(f), 0), true
}

func Audience(v json.RawMessage, want string) bool {
	if Str(v) == want {
		return true
	}
	var list []string
	if json.Unmarshal(v, &list) != nil {
		return false
	}
	for _, a := range list {
		if a == want {
			return true
		}
	}
	return false
}

// Printable: a subject must be a stable, loggable key (no NUL for Postgres, no U+FFFD collisions).
func Printable(s string) bool {
	if s == "" || len(s) > 255 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func StrictJSON(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}
