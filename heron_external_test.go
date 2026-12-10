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
