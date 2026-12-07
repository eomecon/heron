package agent

import "github.com/eomecon/heron/internal/jsonx"
import "fmt"
import "net/http"
import "net/http/httptest"
import "sync/atomic"
import "testing"
import "time"
import "github.com/eomecon/heron/internal/env"
import "github.com/eomecon/heron/internal/model"

// responsesProvider replays a script of Responses API bodies.
func responsesProvider(t *testing.T, replies []string) *httptest.Server {
	t.Helper()
	var n int64
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		jsonx.NewDecoder(r.Body).Decode(&body)
		i := int(atomic.AddInt64(&n, 1)) - 1
		if i >= len(replies) {
			i = len(replies) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, replies[i])
	}))
}

func respCall(callID, command, status, incomplete string) string {
	args, _ := jsonx.Marshal(map[string]string{"command": command})
	body := map[string]any{
		"object": "response",
		"status": status,
		"output": []any{
			map[string]any{
				"type":    "message",
				"role":    "assistant",
				"content": []any{map[string]any{"type": "output_text", "text": "working"}},
			},
			map[string]any{
				"type":      "function_call",
				"call_id":   callID,
				"name":      "bash",
				"arguments": string(args),
			},
		},
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15},
	}
	if incomplete != "" {
		body["incomplete_details"] = map[string]any{"reason": incomplete}
	}
	raw, _ := jsonx.Marshal(body)
	return string(raw)
}

func respText(text string) string {
	body := map[string]any{
		"object": "response",
		"status": "completed",
		"output": []any{
			map[string]any{
				"type":    "message",
				"role":    "assistant",
				"content": []any{map[string]any{"type": "output_text", "text": text}},
			},
		},
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15},
	}
	raw, _ := jsonx.Marshal(body)
	return string(raw)
}

func newResponsesAgent(t *testing.T, url string, settings Settings) *Agent {
	t.Helper()
	cfg := model.Config{
		Name:        "fake",
		BaseURL:     url,
		APIKey:      "k",
		TimeoutSecs: 10,
		MaxRetries:  1,
		PriceInput:  1,
		PriceOutput: 1,
	}
	settings.SystemTemplate = "sys"
	settings.InstanceTemplate = "task: {{task}}"
	settings.FormatErrorTemplate = "bad output\n<error>{{error}}</error>"
	if settings.MaxConsecutiveFmtErr == 0 {
		settings.MaxConsecutiveFmtErr = 3
	}
	a := New(settings, model.NewResponses(cfg, func(string) string { return "" }), env.NewLocal("", nil, 5*time.Second))
	a.Parser = ResponsesParser{}
	return a
}

func TestResponsesLoopSubmits(t *testing.T) {
	srv := responsesProvider(t, []string{
		respCall("call_1", "echo hi; exit 3", "incomplete", "max_output_tokens"),
		respText("no tool call here"),
		respCall("call_3", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT; echo all good", "completed", ""),
	})
	defer srv.Close()

	a := newResponsesAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 6})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v", exit["exit_status"])
	}
	if exit["submission"] != "all good\n" {
		t.Fatalf("submission = %q", exit["submission"])
	}
	if a.NCalls != 3 {
		t.Fatalf("n_calls = %d", a.NCalls)
	}
}

func TestResponsesObservationsUseCallID(t *testing.T) {
	srv := responsesProvider(t, []string{
		respCall("call_abc", "echo out", "completed", ""),
		respCall("call_def", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT", "completed", ""),
	})
	defer srv.Close()

	a := newResponsesAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 4})
	a.Task("do it", nil)

	found := false
	for _, m := range a.Msgs {
		if m["type"] == "function_call_output" {
			found = true
			if m["call_id"] != "call_abc" && m["call_id"] != "call_def" {
				t.Fatalf("call_id = %v", m["call_id"])
			}
			if _, ok := m["role"]; ok {
				t.Fatal("a function_call_output must not carry a role")
			}
		}
	}
	if !found {
		t.Fatal("no function_call_output messages were produced")
	}
}

func TestResponsesFormatErrorUsesMessageShape(t *testing.T) {
	srv := responsesProvider(t, []string{respText("nothing")})
	defer srv.Close()

	a := newResponsesAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 10, MaxConsecutiveFmtErr: 2})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "RepeatedFormatError" {
		t.Fatalf("exit_status = %v", exit["exit_status"])
	}
	sawCorrective := false
	for _, m := range a.Msgs {
		if m.Extra()["interrupt_type"] != "FormatError" {
			continue
		}
		sawCorrective = true
		// The Responses input shape: type/role/content parts, no bare "content" string.
		if m["type"] != "message" {
			t.Fatalf("corrective type = %v", m["type"])
		}
		parts, ok := m["content"].([]any)
		if !ok || len(parts) != 1 {
			t.Fatalf("corrective content = %#v", m["content"])
		}
		if parts[0].(map[string]any)["type"] != "input_text" {
			t.Fatalf("part = %#v", parts[0])
		}
	}
	if !sawCorrective {
		t.Fatal("no corrective message was added")
	}
}

func TestResponsesHumanCommandBecomesUserMessage(t *testing.T) {
	srv := responsesProvider(t, []string{respText("unused")})
	defer srv.Close()

	a := newResponsesAgent(t, srv.URL, Settings{Mode: "human", StepLimit: 3})
	n := 0
	a.HumanPrompt = func() (string, bool) {
		n++
		if n == 1 {
			return "echo human-resp", true
		}
		return "", false
	}
	a.Task("unused", nil)

	sawUserObservation := false
	for _, m := range a.Msgs {
		if m["type"] == "message" && m["role"] == "user" {
			if raw, ok := m.Extra()["raw_output"].(string); ok && containsStr(raw, "human-resp") {
				sawUserObservation = true
			}
		}
	}
	if !sawUserObservation {
		t.Fatal("a human command did not produce a user-shaped observation")
	}
	if a.NCalls != 0 {
		t.Fatalf("n_calls = %d, want 0", a.NCalls)
	}
}
