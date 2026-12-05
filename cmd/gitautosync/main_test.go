package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDoctor(t *testing.T) {
	var b bytes.Buffer
	if run([]string{"doctor"}, &b) != 0 {
		t.Fatal("doctor failed")
	}
	var v map[string]any
	if json.Unmarshal(b.Bytes(), &v) != nil || v["production"] != "HOLD" || v["external_operations"] != false || v["version"] != "0.0.4-exp" {
		t.Fatal("incorrect diagnosis")
	}
}
func TestRejectExternalOperations(t *testing.T) {
	for _, a := range [][]string{{"push"}, {"lab", "/some/project"}, {"register"}, {"doctor", "--path"}} {
		var b bytes.Buffer
		if run(a, &b) != 2 {
			t.Fatal("unexpected command accepted")
		}
	}
}
