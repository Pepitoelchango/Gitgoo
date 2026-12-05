// Package localapi is an in-process read-only wire-contract experiment.
// It opens no socket or pipe, authenticates no operating-system principal, and
// exposes no mutation. An eventual transport must establish trusted scope.
package localapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"orionsoftware/gitautosync/internal/reservation"
	"time"
)

const MaxRequestBytes = 4096

var ErrRequest = errors.New("invalid read-only request")
var ErrDenied = errors.New("query unavailable or denied")

type Query struct {
	Version    int    `json:"version"`
	RequestID  string `json:"request_id"`
	Method     string `json:"method"`
	Repository string `json:"repository"`
}
type Reply struct {
	Version    int                `json:"version"`
	RequestID  string             `json:"request_id"`
	Evidence   string             `json:"evidence"`
	ObservedAt time.Time          `json:"observed_at"`
	Status     reservation.Status `json:"status"`
}

// Parse permits field ordering and whitespace, but rejects duplicate, unknown,
// missing, null or trailing fields. No arbitrary filesystem paths or methods.
func Parse(data []byte) (Query, error) {
	var q Query
	if len(data) == 0 || len(data) > MaxRequestBytes {
		return q, ErrRequest
	}
	d := json.NewDecoder(bytes.NewReader(data))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return q, ErrRequest
	}
	var seen uint8
	for d.More() {
		t, e = d.Token()
		if e != nil {
			return Query{}, ErrRequest
		}
		k, ok := t.(string)
		if !ok {
			return Query{}, ErrRequest
		}
		var bit uint8
		var dest any
		switch k {
		case "version":
			bit = 1
			dest = &q.Version
		case "request_id":
			bit = 2
			dest = &q.RequestID
		case "method":
			bit = 4
			dest = &q.Method
		case "repository":
			bit = 8
			dest = &q.Repository
		default:
			return Query{}, ErrRequest
		}
		if seen&bit != 0 {
			return Query{}, ErrRequest
		}
		seen |= bit
		var raw json.RawMessage
		if d.Decode(&raw) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, dest) != nil {
			return Query{}, ErrRequest
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') || seen != 15 {
		return Query{}, ErrRequest
	}
	if _, e = d.Token(); e != io.EOF {
		return Query{}, ErrRequest
	}
	if q.Version != 1 || !reservation.ValidID(q.RequestID) || q.Method != "reservation.status" || !reservation.ValidRepository(q.Repository) {
		return Query{}, ErrRequest
	}
	return q, nil
}

// QueryStatus uses a single repo scope supplied by a trusted caller adapter.
// This scope is not client-provided identity or an authentication mechanism.
// Unknown and unauthorized repositories return the same public error.
func QueryStatus(r *reservation.Registry, scope string, data []byte, now time.Time) (Reply, error) {
	q, e := Parse(data)
	if e != nil {
		return Reply{}, e
	}
	if !reservation.ValidRepository(scope) || scope != q.Repository {
		return Reply{}, ErrDenied
	}
	s, e := r.View(scope, now)
	if e != nil {
		return Reply{}, ErrDenied
	}
	return Reply{Version: 1, RequestID: q.RequestID, Evidence: "volatile_fixture_observation_not_authority", ObservedAt: now.UTC(), Status: s}, nil
}
