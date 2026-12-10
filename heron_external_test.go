// Package heron_test is the view from another module: it imports only
// github.com/eomecon/heron and nothing from internal/, which Go rejects for
// code outside this module. If a Client can be implemented here, it can be
// implemented in xylem.
package heron_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eomecon/heron"
)

// scriptClient plays a fixed two-reply script and records what it is shown.
// It is written the way a client in another module has to be written.
type scriptClient struct {
	got [][]heron.Message
}

func (s *scriptClient) Query(msgs []heron.Message) (heron.Message, error) {
	s.got = append(s.got, msgs)
	switch len(s.got) {
	case 1:
		return toolCall("call_1", "echo observed > where.txt && cat where.txt"), nil
	case 2:
		return toolCall("call_2", `printf 'COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\nthe workdir is writable'`), nil
	}
	return nil, fmt.Errorf("scriptClient: unexpected call %d", len(s.got))
}

// toolCall replies the way an OpenAI-compatible provider does.
func toolCall(id, command string) heron.Message {
	args, _ := json.Marshal(map[string]string{"command": command})
	return heron.Message{
		"role": "assistant",
		"tool_calls": []any{map[string]any{
			"id":       id,
			"type":     "function",
			"function": map[string]any{"name": "bash", "arguments": string(args)},
		}},
	}
}

func TestExternalClientRunsATaskToSubmission(t *testing.T) {
	dir := t.TempDir()
	client := &scriptClient{}
	var events []heron.Event

	res, err := heron.Run(context.Background(),
		heron.Task{Instruction: "leave a note in the workdir", Workdir: dir},
		heron.Options{
			Client:   client,
			MaxSteps: 5,
			OnEvent:  func(e heron.Event) { events = append(events, e) },
		})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res == nil {
		t.Fatal("Run returned a nil Result")
	}
	if res.Output != "the workdir is writable" {
		t.Errorf("Output = %q, want the submission printed after the finish marker", res.Output)
	}
	if res.Steps != 2 {
		t.Errorf("Steps = %d, want 2 model calls", res.Steps)
	}

	// The command really ran inside Task.Workdir.
	note, err := os.ReadFile(filepath.Join(dir, "where.txt"))
	if err != nil {
		t.Fatalf("the command did not run in Workdir: %v", err)
	}
	if strings.TrimSpace(string(note)) != "observed" {
		t.Errorf("where.txt = %q, want %q", note, "observed")
	}

	// First call: the rendered prompt and nothing else.
	if len(client.got) != 2 {
		t.Fatalf("Query was called %d times, want 2", len(client.got))
	}
	if got := roles(client.got[0]); got != "system,user" {
		t.Errorf("first call saw roles %q, want system,user", got)
	}
	if c, _ := client.got[0][1]["content"].(string); !strings.Contains(c, "leave a note in the workdir") {
		t.Errorf("first call's user message does not carry the instruction: %q", c)
	}

	// Second call: our tool call came back as we sent it, and the tool
	// result is addressed to it by id.
	second := client.got[1]
	if got := roles(second); got != "system,user,assistant,tool" {
		t.Fatalf("second call saw roles %q, want system,user,assistant,tool", got)
	}
	if second[2]["tool_calls"] == nil {
		t.Errorf("second call's assistant message lost its tool_calls: %v", second[2])
	}
	if id, _ := second[3]["tool_call_id"].(string); id != "call_1" {
		t.Errorf("tool result has tool_call_id %q, want call_1", id)
	}
	if c, _ := second[3]["content"].(string); !strings.Contains(c, "observed") {
		t.Errorf("tool result does not carry the command output: %q", c)
	}

	// Nothing internal leaks into what a Client sees.
	for turn, msgs := range client.got {
		for i, m := range msgs {
			if _, ok := m["extra"]; ok {
				t.Errorf("call %d, message %d carries heron's internal \"extra\"", turn+1, i)
			}
		}
	}

	// Events reached the caller, ending in a summary of the submission.
	var done string
	for _, e := range events {
		if e.Kind == "done" {
			done = e.Detail
		}
	}
	if !strings.HasPrefix(done, "status=Submitted steps=2") {
		t.Errorf("done event = %q, want a summary starting with status=Submitted steps=2", done)
	}
}

func roles(msgs []heron.Message) string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		r, _ := m["role"].(string)
		out[i] = r
	}
	return strings.Join(out, ",")
}

// countingClient records how many model requests it received and never
// returns a usable reply. It exists to prove that a fail-fast path makes no
// model request at all.
type countingClient struct {
	calls int
}

func (c *countingClient) Query(msgs []heron.Message) (heron.Message, error) {
	c.calls++
	return nil, fmt.Errorf("countingClient: this client must not be called")
}

// TestModeConfirmApprovedRunsToSubmission proves that an approved confirm
// lets the run finish normally, and that Confirm sees the command as a shell
// Action.
func TestModeConfirmApprovedRunsToSubmission(t *testing.T) {
	dir := t.TempDir()
	client := &scriptClient{}
	var seen []heron.Action

	res, err := heron.Run(context.Background(),
		heron.Task{Instruction: "leave a note in the workdir", Workdir: dir},
		heron.Options{
			Client:   client,
			MaxSteps: 5,
			Mode:     heron.ModeConfirm,
			Confirm: func(ctx context.Context, a heron.Action) (bool, error) {
				seen = append(seen, a)
				return true, nil
			},
		})
	if err != nil {
		t.Fatalf("Run with an approved confirm: %v", err)
	}
	if res == nil || res.Output != "the workdir is writable" {
		t.Fatalf("Run = %+v, want the submission", res)
	}
	if len(seen) == 0 {
		t.Fatal("Confirm was never called under ModeConfirm")
	}
	if seen[0].Kind != "shell" {
		t.Errorf("Action.Kind = %q, want \"shell\"", seen[0].Kind)
	}
	if !strings.Contains(seen[0].Target, "echo observed") {
		t.Errorf("Action.Target = %q, want the command text", seen[0].Target)
	}
}

// TestModeConfirmRejectedAbortsWithAction proves that a rejected confirm
// aborts the run and that the error names the rejected action.
func TestModeConfirmRejectedAbortsWithAction(t *testing.T) {
	dir := t.TempDir()
	client := &scriptClient{}

	_, err := heron.Run(context.Background(),
		heron.Task{Instruction: "leave a note in the workdir", Workdir: dir},
		heron.Options{
			Client:   client,
			MaxSteps: 5,
			Mode:     heron.ModeConfirm,
			Confirm:  func(ctx context.Context, a heron.Action) (bool, error) { return false, nil },
		})
	if err == nil {
		t.Fatal("Run returned nil error, want an abort on rejection")
	}
	if !strings.Contains(err.Error(), "echo observed") {
		t.Errorf("error = %q, want it to name the rejected action (echo observed ...)", err)
	}
	// The rejected command must not have run.
	if _, statErr := os.Stat(filepath.Join(dir, "where.txt")); statErr == nil {
		t.Error("where.txt exists: the rejected command ran anyway")
	}
}

// TestModeConfirmWithoutConfirmFailsFast proves that ModeConfirm with a nil
// Confirm returns an error before any model request is made.
func TestModeConfirmWithoutConfirmFailsFast(t *testing.T) {
	client := &countingClient{}

	_, err := heron.Run(context.Background(),
		heron.Task{Instruction: "leave a note in the workdir", Workdir: t.TempDir()},
		heron.Options{
			Client:   client,
			MaxSteps: 5,
			Mode:     heron.ModeConfirm,
			// Confirm deliberately omitted.
		})
	if err == nil {
		t.Fatal("Run returned nil error, want fail-fast on ModeConfirm without Confirm")
	}
	if client.calls != 0 {
		t.Errorf("client was called %d time(s), want 0 (fail-fast before any model request)", client.calls)
	}
}

// TestUnknownModeValueRejected proves that a misspelled Mode (or any value
// other than "" / ModeYolo / ModeConfirm) is rejected before any model
// request is made. This prevents the silent degradation to yolo that would
// execute actions without approval.
func TestUnknownModeValueRejected(t *testing.T) {
	client := &countingClient{}

	_, err := heron.Run(context.Background(),
		heron.Task{Instruction: "leave a note in the workdir", Workdir: t.TempDir()},
		heron.Options{
			Client:   client,
			MaxSteps: 5,
			Mode:     "confrim", // misspelled
		})
	if err == nil {
		t.Fatal("Run returned nil error, want rejection of unknown Mode value")
	}
	if !strings.Contains(err.Error(), "confrim") {
		t.Errorf("error = %q, want it to mention the invalid Mode value", err)
	}
	if client.calls != 0 {
		t.Errorf("client was called %d time(s), want 0 (unknown Mode must not reach the model)", client.calls)
	}
}
