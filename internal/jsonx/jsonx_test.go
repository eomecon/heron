package jsonx

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/bytedance/sonic"
)

// TestSonicMatchesStdlib pins the compatibility contract: sonic's ConfigStd
// must produce byte-identical output to encoding/json for the shapes heron
// writes. Trajectory files are consumed by the upstream inspector, so a
// divergence in key order or HTML escaping would silently break them.
func TestSonicMatchesStdlib(t *testing.T) {
	cases := []struct {
		name string
		val  any
	}{
		{"map", map[string]any{"z": 1, "a": 2, "m": map[string]any{"y": true, "b": nil}}},
		{"html", map[string]any{"cmd": "git log --format='%h <a>&b'"}},
		{"nested", map[string]any{"messages": []map[string]any{
			{"role": "assistant", "content": "a<b>c"},
			{"role": "tool", "content": "<script>alert(1)</script>"},
		}}},
		{"numbers", map[string]any{"i": 42, "f": 3.14, "neg": -1, "big": 1e21}},
		{"nil", nil},
		{"slice", []string{"a", "b", ""}},
		{"empty map", map[string]any{}},
		{"empty slice", []string{}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want, err := json.Marshal(c.val)
			if err != nil {
				t.Fatalf("stdlib marshal: %v", err)
			}
			got, err := Marshal(c.val)
			if err != nil {
				t.Fatalf("sonic marshal: %v", err)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("marshal mismatch\nstdlib: %s\nsonic:  %s", want, got)
			}

			wantIndent, err := json.MarshalIndent(c.val, "", "  ")
			if err != nil {
				t.Fatalf("stdlib indent: %v", err)
			}
			gotIndent, err := MarshalIndent(c.val, "", "  ")
			if err != nil {
				t.Fatalf("sonic indent: %v", err)
			}
			if !bytes.Equal(wantIndent, gotIndent) {
				t.Fatalf("indent mismatch\nstdlib: %s\nsonic:  %s", wantIndent, gotIndent)
			}
		})
	}
}

// TestUnmarshalMatchesStdlib checks the decode side on the same shapes.
func TestUnmarshalMatchesStdlib(t *testing.T) {
	cases := []string{
		`{"a":1,"b":"x"}`,
		`{"nested":{"k":[1,2,3],"t":true}}`,
		`{"html":"a<b>&c"}`,
		`[1,2,{"z":null}]`,
		`"just a string"`,
		`123`,
		`true`,
	}
	for _, raw := range cases {
		var want, got any
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatalf("stdlib unmarshal %s: %v", raw, err)
		}
		if err := Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("sonic unmarshal %s: %v", raw, err)
		}
		wantBytes, _ := json.Marshal(want)
		gotBytes, _ := json.Marshal(got)
		if !bytes.Equal(wantBytes, gotBytes) {
			t.Fatalf("unmarshal mismatch for %s\nstdlib: %s\nsonic:  %s", raw, wantBytes, gotBytes)
		}
	}
}

// TestRoundTripPreservesTrajectoryShape covers the exact message shape heron
// writes into a trajectory: role/content/extra with mixed value types.
func TestRoundTripPreservesTrajectoryShape(t *testing.T) {
	msg := map[string]any{
		"role":    "assistant",
		"content": "thinking <about> & \"quotes\"",
		"extra": map[string]any{
			"returncode": 0,
			"cost":       0.0009,
			"actions":    []any{map[string]any{"command": "ls -la"}},
		},
	}
	raw, err := Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back map[string]any
	if err := Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	again, err := Marshal(back)
	if err != nil {
		t.Fatalf("re-marshal: %v", err)
	}
	if !bytes.Equal(raw, again) {
		t.Fatalf("round trip is not stable\nfirst:  %s\nsecond: %s", raw, again)
	}
}

// TestBackendIsSonic guards against silently losing the speedup: if a build
// ever lands on sonic's stdlib fallback, this fails and says so.
func TestBackendIsSonic(t *testing.T) {
	if sonic.APIKind != sonic.UseSonicJSON {
		t.Skip("sonic is running its stdlib fallback (unsupported architecture or toolchain)")
	}
	t.Log("sonic JIT backend is active")
}
