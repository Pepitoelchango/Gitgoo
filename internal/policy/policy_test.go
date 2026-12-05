package policy

import (
	"encoding/json"
	"testing"
)

func TestDefault(t *testing.T) {
	b, _ := json.Marshal(Default())
	c, e := Parse(b)
	if e != nil || c != Default() {
		t.Fatal("default rejected")
	}
}
func TestRejectPolicy(t *testing.T) {
	cases := map[string]string{
		"empty": `{}`, "null": `null`, "missing": `{"schema":1,"mode":"synthetic_only","automation":false}`, "null field": `{"schema":1,"mode":"synthetic_only","automation":null,"remote":false}`, "duplicate": `{"schema":1,"mode":"synthetic_only","automation":true,"automation":false,"remote":false}`, "unknown": `{"schema":1,"mode":"synthetic_only","automation":false,"remote":false,"extra":1}`, "remote": `{"schema":1,"mode":"synthetic_only","automation":false,"remote":true}`, "automation": `{"schema":1,"mode":"synthetic_only","automation":true,"remote":false}`, "schema": `{"schema":2,"mode":"synthetic_only","automation":false,"remote":false}`, "mode": `{"schema":1,"mode":"production","automation":false,"remote":false}`, "trailing": `{"schema":1,"mode":"synthetic_only","automation":false,"remote":false} {}`, "case": `{"Schema":1,"mode":"synthetic_only","automation":false,"remote":false}`, "wrong type": `{"schema":"1","mode":"synthetic_only","automation":false,"remote":false}`}
	for k, v := range cases {
		t.Run(k, func(t *testing.T) {
			if _, e := Parse([]byte(v)); e == nil {
				t.Fatal("invalid policy accepted")
			}
		})
	}
}
