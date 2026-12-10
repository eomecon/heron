package heron

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eomecon/heron/internal/msg"
)

// stubClient fails the test if Run ever reaches the transport: every case
// here must be turned away before the first model call.
type stubClient struct{}

func (stubClient) Query([]msg.Message) (msg.Message, error) {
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
	}{
		{
			name: "nothing but MaxSteps",
			opts: Options{MaxSteps: 3},
			want: []string{"Options.Client is nil", "Options.Gateway", "Options.Token", "Options.Model"},
		},
		{
			name: "only Gateway",
			opts: Options{MaxSteps: 3, Gateway: "http://127.0.0.1:1/v1", Model: "m"},
			want: []string{"Options.Token"},
		},
		{
			name: "only Token",
			opts: Options{MaxSteps: 3, Token: "dev-token", Model: "m"},
			want: []string{"Options.Gateway"},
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

func TestRunAcceptsCompleteOptions(t *testing.T) {
	// Validation passes and nothing runs: a canceled context stops Run
	// before the default client is built, so no network is touched.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, Task{Instruction: "list files"}, Options{
		Gateway:  "http://127.0.0.1:1/v1",
		Token:    "dev-token",
		Model:    "m",
		MaxSteps: 1,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want an error wrapping context.Canceled", err)
	}
}
