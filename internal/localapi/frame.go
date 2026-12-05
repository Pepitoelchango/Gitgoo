package localapi

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"orionsoftware/gitautosync/internal/reservation"
	"time"
)

// Frame is four bytes of big-endian unsigned length followed by UTF-8 JSON.
// This is a provisional transport-independent contract, not a Chuck protocol
// compatibility claim. The eventual IPC adapter must authenticate, scope,
// set read/write deadlines, limit sessions and close on any protocol error.
var ErrFrame = errors.New("invalid or incomplete local API frame")

func ReadFrame(r io.Reader) ([]byte, error) {
	var h [4]byte
	if _, e := io.ReadFull(r, h[:]); e != nil {
		return nil, ErrFrame
	}
	n := binary.BigEndian.Uint32(h[:])
	if n == 0 || n > MaxRequestBytes {
		return nil, ErrFrame
	}
	b := make([]byte, int(n))
	if _, e := io.ReadFull(r, b); e != nil {
		return nil, ErrFrame
	}
	return b, nil
}

func WriteFrame(w io.Writer, body []byte) error {
	if len(body) == 0 || len(body) > MaxRequestBytes {
		return ErrFrame
	}
	var h [4]byte
	binary.BigEndian.PutUint32(h[:], uint32(len(body)))
	for _, p := range [][]byte{h[:], body} {
		n, e := w.Write(p)
		if e != nil || n != len(p) {
			return ErrFrame
		}
	}
	return nil
}

// ServeOne processes exactly one read-only request using trusted caller scope.
// No retries or partial response recovery are performed. A transport failure
// never changes registry state. Do not attach to an untrusted unbounded stream.
func ServeOne(r io.Reader, w io.Writer, registry *reservation.Registry, scope string, now time.Time) error {
	request, e := ReadFrame(r)
	if e != nil {
		return e
	}
	reply, e := QueryStatus(registry, scope, request, now)
	if e != nil {
		return e
	}
	body, e := json.Marshal(reply)
	if e != nil {
		return ErrFrame
	}
	return WriteFrame(w, body)
}
