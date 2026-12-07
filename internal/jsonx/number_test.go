package jsonx

import (
	stdjson "encoding/json"
	"fmt"
	"testing"
)

// TestUnmarshalNumberType pins a subtle compatibility point: when the
// target is map[string]any, encoding/json decodes every JSON number into
// float64. sonic could use a narrower type, which would change how the
// number is re-encoded and what the upstream inspector reads back.
func TestUnmarshalNumberType(t *testing.T) {
	raw := []byte(`{"i":1,"f":1.5,"big":12345678901234567890,"exp":1e3,"neg":-42}`)

	var std map[string]any
	if err := stdjson.Unmarshal(raw, &std); err != nil {
		t.Fatalf("stdlib: %v", err)
	}
	var son map[string]any
	if err := Unmarshal(raw, &son); err != nil {
		t.Fatalf("sonic: %v", err)
	}

	for _, k := range []string{"i", "f", "big", "exp", "neg"} {
		sv, sok := std[k]
		nv, nok := son[k]
		if sok != nok {
			t.Errorf("%s: presence differs (stdlib=%v sonic=%v)", k, sok, nok)
			continue
		}
		if fmt.Sprintf("%T", sv) != fmt.Sprintf("%T", nv) {
			t.Errorf("%s: type differs: stdlib=%T(%v) sonic=%T(%v)", k, sv, sv, nv, nv)
		}
	}
}

// TestNumberRoundTripParity checks that decoding and re-encoding yields the
// same bytes from both backends.
func TestNumberRoundTripParity(t *testing.T) {
	raw := []byte(`{"i":1,"f":1.5,"big":12345678901234567890,"exp":1e3,"neg":-42}`)

	var std map[string]any
	if err := stdjson.Unmarshal(raw, &std); err != nil {
		t.Fatalf("stdlib: %v", err)
	}
	var son map[string]any
	if err := Unmarshal(raw, &son); err != nil {
		t.Fatalf("sonic: %v", err)
	}

	stdOut, err := stdjson.Marshal(std)
	if err != nil {
		t.Fatalf("stdlib marshal: %v", err)
	}
	sonOut, err := Marshal(son)
	if err != nil {
		t.Fatalf("sonic marshal: %v", err)
	}
	if string(stdOut) != string(sonOut) {
		t.Errorf("round trip differs:\n  stdlib: %s\n  sonic:  %s", stdOut, sonOut)
	}
}
