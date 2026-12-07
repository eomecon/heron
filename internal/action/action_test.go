package action

import "testing"

func TestParseOK(t *testing.T) {
	calls := []ToolCall{
		{ID: "c1", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "bash", Arguments: `{"command":"ls"}`}},
	}
	actions, errMsg := Parse(calls)
	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if len(actions) != 1 || actions[0]["command"] != "ls" || actions[0]["tool_call_id"] != "c1" {
		t.Fatalf("bad actions: %v", actions)
	}
}

func TestParseNoCalls(t *testing.T) {
	_, errMsg := Parse(nil)
	if errMsg == "" {
		t.Fatal("expected an error message")
	}
}

func TestParseUnknownTool(t *testing.T) {
	calls := []ToolCall{
		{ID: "c1", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "python", Arguments: `{"command":"ls"}`}},
	}
	_, errMsg := Parse(calls)
	if errMsg == "" {
		t.Fatal("expected an error message for an unknown tool")
	}
	if !contains(errMsg, "Unknown tool") {
		t.Fatalf("message did not mention the tool: %s", errMsg)
	}
}

func TestClipKeepsBothEnds(t *testing.T) {
	long := ""
	for i := 0; i < ClipLimit * 2; i++ {
		long += "x"
	}
	seen := observationText(map[string]any{
		"output":         long,
		"returncode":     0,
		"exception_info": "",
	})
	if !contains(seen, "output_head") || !contains(seen, "output_tail") {
		t.Fatalf("long output was not clipped: %d bytes", len(seen))
	}
	if !contains(seen, "elided_chars") {
		t.Fatal("clip did not report elided_chars")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i < len(s) - len(sub) + 1; i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}