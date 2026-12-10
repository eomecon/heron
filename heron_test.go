package heron

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eomecon/heron/internal/model"
)

// stubClient fails the test if Run ever reaches the transport: every case
// here must be turned away before the first model call.
type stubClient struct{}

func (stubClient) Query([]Message) (Message, error) {
	return nil, errors.New("stubClient: Query must not be called")
}

func TestRunRejectsEmptyTask(t *testing.T) {
	for name, task := range map[string]Task{
		"zero Task":  {},
		"blank task": {Instruction: " \n\t"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Run(context.Background(), task, Options{Client: stubClient{}, MaxSteps: 1})
			const want = "heron: invalid arguments: Task.Instruction is empty"
			if err == nil || err.Error() != want {
				t.Fatalf("got %v, want %q", err, want)
			}
		})
	}
}

func TestRunRejectsNilClientWithoutGatewayAndToken(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		want []string
		not  []string
	}{
		{
			name: "nothing but MaxSteps",
			opts: Options{MaxSteps: 3},
			want: []string{"Options.Client is nil", "Options.Gateway", "Options.Token"},
			// Model is optional: it defaults to "auto" and must not be demanded.
			not: []string{"Options.Model"},
		},
		{
			name: "only Gateway",
			opts: Options{MaxSteps: 3, Gateway: "http://127.0.0.1:1/v1"},
			want: []string{"Options.Token"},
			not:  []string{"Options.Gateway"},
		},
		{
			name: "only Token",
			opts: Options{MaxSteps: 3, Token: "dev-token"},
			want: []string{"Options.Gateway"},
			not:  []string{"Options.Token"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Run(context.Background(), Task{Instruction: "list files"}, tc.opts)
			if err == nil {
				t.Fatal("got nil error, want the missing-transport error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %s", err, want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(err.Error(), not) {
					t.Errorf("error %q names %s, which is not missing", err, not)
				}
			}
		})
	}
}

func TestRunRejectsOptionsWithNoGatewayTokenOrMaxSteps(t *testing.T) {
	task := Task{Instruction: "list files"}

	// Gateway, Token and MaxSteps all unset with a client injected: the
	// transport is fine, but the run would be unbounded.
	_, err := Run(context.Background(), task, Options{Client: stubClient{}})
	const want = "heron: invalid arguments: Options.MaxSteps must be greater than 0, got 0"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}

	// The zero Options names both problems: no transport, and no bound.
	_, err = Run(context.Background(), task, Options{})
	for _, want := range []string{"Options.Client is nil", "Options.Gateway", "Options.Token", "Options.MaxSteps must be greater than 0"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error naming %s", err, want)
		}
	}
}

func TestRunAcceptsOptionsWithoutEveryField(t *testing.T) {
	// Each of these passes validation and stops at the context check, so
	// nothing is built and no network is touched.
	cases := []struct {
		name string
		opts Options
	}{
		{"default client with Model left empty", Options{
			Gateway: "http://127.0.0.1:1/v1", Token: "dev-token", MaxSteps: 1}},
		{"injected client without Gateway, Token or Model", Options{
			Client: stubClient{}, MaxSteps: 1}},
		{"injected client ignores stray Gateway, Token and Model", Options{
			Client: stubClient{}, MaxSteps: 1,
			Gateway: "not a url", Token: "not a token", Model: "not a model"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := Run(ctx, Task{Instruction: "list files"}, tc.opts)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v, want an error wrapping context.Canceled", err)
			}
		})
	}
}

func TestFromClientReply(t *testing.T) {
	// A provider-shaped reply: tool_calls top-level, arguments as JSON text.
	wire := Message{
		"role": "assistant",
		"tool_calls": []any{map[string]any{
			"id":   "call_1",
			"type": "function",
			"function": map[string]any{
				"name":      "bash",
				"arguments": `{"command":"ls"}`,
			},
		}},
	}
	m, err := fromClientReply(wire)
	if err != nil {
		t.Fatalf("wire reply: %v", err)
	}
	calls := model.ToolCalls(m)
	if len(calls) != 1 || calls[0].ID != "call_1" || calls[0].Function.Name != "bash" ||
		calls[0].Function.Arguments != `{"command":"ls"}` {
		t.Fatalf("decoded tool calls = %+v", calls)
	}
	if m["tool_calls"] == nil {
		t.Error("the provider-shaped tool_calls were dropped from the message")
	}
	if _, mutated := wire["extra"]; mutated {
		t.Error("the caller's reply map was mutated")
	}

	// A reply that already carries the typed form is passed through: the
	// same tool calls come back, still typed.
	typed, err := fromClientReply(Message(m))
	if err != nil || len(model.ToolCalls(typed)) != 1 || typed["tool_calls"] == nil {
		t.Errorf("typed reply changed: err=%v", err)
	}

	// A plain reply passes through with no bookkeeping added.
	plain := Message{"role": "assistant", "content": "no commands here"}
	m, err = fromClientReply(plain)
	if _, hasExtra := m["extra"]; err != nil || hasExtra || m.ContentString() != "no commands here" {
		t.Errorf("plain reply changed: %v, %v", m, err)
	}

	// Cost reported under "extra" reaches the loop's accounting.
	m, err = fromClientReply(Message{"role": "assistant", "extra": map[string]any{"cost": 0.25}})
	if err != nil || m.ExtraFloat("cost") != 0.25 {
		t.Errorf("cost under extra was lost: cost=%v err=%v", m.ExtraFloat("cost"), err)
	}

	// Nothing to run is an error, not a silent empty conversation turn.
	if _, err := fromClientReply(nil); err == nil {
		t.Error("a nil reply must be an error")
	}
	bad := Message{"role": "assistant", "tool_calls": map[string]any{"function": map[string]any{"arguments": 7}}}
	if _, err := fromClientReply(bad); err == nil || !strings.Contains(err.Error(), "wire shape") {
		t.Errorf("malformed tool_calls: got %v, want the wire-shape error", err)
	}
}
