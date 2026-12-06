package action

import "testing"
import "github.com/eomecon/heron/internal/msg"

func TestResponsesToolIsFlat(t *testing.T) {
	tool := ResponsesTool()
	if tool["type"] != "function" {
		t.Fatalf("type = %v", tool["type"])
	}
	if tool["name"] != "bash" {
		t.Fatalf("name = %v", tool["name"])
	}
	// The Responses schema has no nested "function" key.
	if _, ok := tool["function"]; ok {
		t.Fatal("the tool schema was not flattened")
	}
	if _, ok := tool["parameters"]; !ok {
		t.Fatal("parameters missing")
	}
}

func TestParseResponsesOK(t *testing.T) {
	items := []map[string]any{
		{"type": "message", "role": "assistant", "content": []any{}},
		{"type": "function_call", "call_id": "call_1", "name": "bash", "arguments": `{"command":"ls -la"}`},
	}
	actions, errMsg := ParseResponses(items)
	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if len(actions) != 1 {
		t.Fatalf("len = %d", len(actions))
	}
	if actions[0]["command"] != "ls -la" {
		t.Fatalf("command = %v", actions[0]["command"])
	}
	// function_call_output must reference call_id, not the item id.
	if actions[0]["tool_call_id"] != "call_1" {
		t.Fatalf("tool_call_id = %v", actions[0]["tool_call_id"])
	}
}

func TestParseResponsesNoCalls(t *testing.T) {
	items := []map[string]any{
		{"type": "message", "role": "assistant", "content": []any{}},
	}
	_, errMsg := ParseResponses(items)
	if errMsg == "" {
		t.Fatal("expected an error message")
	}
}

func TestParseResponsesUnknownTool(t *testing.T) {
	items := []map[string]any{
		{"type": "function_call", "call_id": "c1", "name": "python", "arguments": `{"command":"ls"}`},
	}
	_, errMsg := ParseResponses(items)
	if !containsStr(errMsg, "Unknown tool") {
		t.Fatalf("message = %q", errMsg)
	}
}

func TestParseResponsesMissingCommand(t *testing.T) {
	items := []map[string]any{
		{"type": "function_call", "call_id": "c1", "name": "bash", "arguments": `{}`},
	}
	_, errMsg := ParseResponses(items)
	if !containsStr(errMsg, "Missing 'command'") {
		t.Fatalf("message = %q", errMsg)
	}
}

func TestParseResponsesBadArguments(t *testing.T) {
	items := []map[string]any{
		{"type": "function_call", "call_id": "c1", "name": "bash", "arguments": `{oops`},
	}
	_, errMsg := ParseResponses(items)
	if !containsStr(errMsg, "Error parsing tool call arguments") {
		t.Fatalf("message = %q", errMsg)
	}
}

func TestFormatResponsesObservation(t *testing.T) {
	m := FormatResponsesObservation(
		map[string]any{"command": "ls", "tool_call_id": "call_1"},
		map[string]any{"output": "a\nb\n", "returncode": 0, "exception_info": ""},
	)
	if m["type"] != "function_call_output" {
		t.Fatalf("type = %v", m["type"])
	}
	if m["call_id"] != "call_1" {
		t.Fatalf("call_id = %v", m["call_id"])
	}
	if m.Extra()["returncode"] != 0 {
		t.Fatalf("returncode = %v", m.Extra()["returncode"])
	}
}

func TestFormatResponsesObservationHumanCommand(t *testing.T) {
	// A human-typed command has no call id, so it becomes a user message.
	m := FormatResponsesObservation(
		map[string]any{"command": "ls"},
		map[string]any{"output": "hi", "returncode": 0, "exception_info": ""},
	)
	if m["type"] != "message" {
		t.Fatalf("type = %v", m["type"])
	}
	if m["role"] != "user" {
		t.Fatalf("role = %v", m["role"])
	}
	parts, ok := m["content"].([]any)
	if !ok || len(parts) != 1 {
		t.Fatalf("content = %#v", m["content"])
	}
	part := parts[0].(map[string]any)
	if part["type"] != "input_text" {
		t.Fatalf("part type = %v", part["type"])
	}
}

func TestFlattenMessagesExpandsResponse(t *testing.T) {
	assistant := msg.Message{
		"role":    "assistant",
		"content": "thinking",
		"object":  "response",
		"output": []map[string]any{
			{"type": "message", "role": "assistant"},
			{"type": "function_call", "call_id": "c1", "name": "bash", "arguments": "{}"},
		},
		"extra": map[string]any{"cost": 0.1},
	}
	msgs := []msg.Message{
		msg.NewMessage("system", "sys", nil),
		assistant,
	}
	flat := FlattenMessages(msgs)

	// The response object is replaced by its two output items.
	if len(flat) != 3 {
		t.Fatalf("len = %d, want 3", len(flat))
	}
	first := flat[0].(map[string]any)
	if first["role"] != "system" {
		t.Fatalf("first = %#v", first)
	}
	call, ok := flat[2].(map[string]any)
	if !ok {
		t.Fatalf("third = %#v", flat[2])
	}
	if call["type"] != "function_call" {
		t.Fatalf("type = %v", call["type"])
	}
	if _, leaked := call["extra"]; leaked {
		t.Fatal("extra leaked into a flattened item")
	}
	for _, item := range flat {
		if m, ok := item.(map[string]any); ok {
			if _, leaked := m["extra"]; leaked {
				t.Fatal("extra leaked into the input")
			}
		}
	}
}

func TestFlattenMessagesAcceptsJSONDecodedOutput(t *testing.T) {
	// After a trajectory reload, output is []any rather than []map[string]any.
	assistant := msg.Message{
		"role":   "assistant",
		"object": "response",
		"output": []any{
			map[string]any{"type": "function_call", "call_id": "c1"},
		},
	}
	flat := FlattenMessages([]msg.Message{assistant})
	if len(flat) != 1 {
		t.Fatalf("len = %d, want 1", len(flat))
	}
	if flat[0].(map[string]any)["type"] != "function_call" {
		t.Fatalf("item = %#v", flat[0])
	}
}
