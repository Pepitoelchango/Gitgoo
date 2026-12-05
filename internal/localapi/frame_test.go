package localapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"orionsoftware/gitautosync/internal/reservation"
	"testing"
	"testing/iotest"
	"time"
)

func framed(t *testing.T, body []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := WriteFrame(&b, body); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestFrameBoundaries(t *testing.T) {
	good := query(repo)
	frame := framed(t, good)
	for _, reader := range []io.Reader{bytes.NewReader(frame), iotest.OneByteReader(bytes.NewReader(frame)), iotest.HalfReader(bytes.NewReader(frame))} {
		got, e := ReadFrame(reader)
		if e != nil || !bytes.Equal(got, good) {
			t.Fatal("fragmented frame failed")
		}
	}
	for name, b := range map[string][]byte{"empty": nil, "partial_header": frame[:2], "partial_body": frame[:len(frame)-1], "zero": {0, 0, 0, 0}, "oversize": {0, 0, 16, 1}, "huge": {255, 255, 255, 255}} {
		t.Run(name, func(t *testing.T) {
			if got, e := ReadFrame(bytes.NewReader(b)); got != nil || !errors.Is(e, ErrFrame) {
				t.Fatal("malformed accepted")
			}
		})
	}
	var h [4]byte
	binary.BigEndian.PutUint32(h[:], MaxRequestBytes+1)
	reader := bytes.NewReader(append(h[:], good...))
	if _, e := ReadFrame(reader); !errors.Is(e, ErrFrame) || reader.Len() != len(good) {
		t.Fatal("oversize consumed payload")
	}
	for _, b := range [][]byte{nil, make([]byte, MaxRequestBytes+1)} {
		if e := WriteFrame(io.Discard, b); !errors.Is(e, ErrFrame) {
			t.Fatal("invalid outgoing frame accepted")
		}
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }
func TestFrameWriteFailure(t *testing.T) {
	if e := WriteFrame(shortWriter{}, query(repo)); !errors.Is(e, ErrFrame) {
		t.Fatal("partial write accepted")
	}
}
func TestServeOneReadOnly(t *testing.T) {
	r, e := reservation.New(id, []string{repo, other}, 4)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	frame := framed(t, query(repo))
	var out bytes.Buffer
	input := bytes.NewReader(append(append([]byte(nil), frame...), frame...))
	if e := ServeOne(input, &out, r, repo, now); e != nil {
		t.Fatal(e)
	}
	if input.Len() != len(frame) {
		t.Fatal("extra frame consumed")
	}
	b, e := ReadFrame(&out)
	if e != nil || out.Len() != 0 {
		t.Fatal("response framing failed")
	}
	var reply Reply
	if json.Unmarshal(b, &reply) != nil || reply.RequestID != id || reply.Status.Phase != reservation.Free || reply.Evidence != "volatile_fixture_observation_not_authority" {
		t.Fatal("bad response")
	}
	for name, data := range map[string][]byte{"scope": framed(t, query(other)), "mutation": framed(t, []byte(`{"version":1,"method":"reservation.release"}`)), "broken": frame[:len(frame)-1]} {
		t.Run(name, func(t *testing.T) {
			out.Reset()
			if ServeOne(bytes.NewReader(data), &out, r, repo, now) == nil || out.Len() != 0 {
				t.Fatal("denied query wrote a response")
			}
		})
	}
	if e := ServeOne(bytes.NewReader(frame), shortWriter{}, r, repo, now); !errors.Is(e, ErrFrame) {
		t.Fatal("write failure hidden")
	}
	status, e := r.View(repo, now)
	if e != nil || status.Phase != reservation.Free {
		t.Fatal("read-only operation mutated registry")
	}
}
