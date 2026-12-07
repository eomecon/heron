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

// fakeProvider replays a fixed script of assistant replies, so the loop can be
// tested without a network or a key.
func fakeProvider(t *testing.T, replies []string) *httptest.Server {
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

// toolReply builds a provider reply with jsonx.Marshal so quoting is always valid.
func toolReply(id, command string) string {
	args, _ := jsonx.Marshal(map[string]string{"command": command})
	resp := map[string]any{
		"choices": []any{
			map[string]any{
				"message": map[string]any{
					"content": "working",
					"tool_calls": []any{
						map[string]any{
							"id":   id,
							"type": "function",
							"function": map[string]any{
								"name":      "bash",
								"arguments": string(args),
							},
						},
					},
				},
				"finish_reason": "tool_calls",
			},
		},
		"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	}
	raw, _ := jsonx.Marshal(resp)
	return string(raw)
}

func textReply(content string) string {
	resp := map[string]any{
		"choices": []any{
			map[string]any{
				"message":       map[string]any{"content": content},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	}
	raw, _ := jsonx.Marshal(resp)
	return string(raw)
}

func newTestAgent(t *testing.T, url string, settings Settings) *Agent {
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
	return New(settings, model.NewChat(cfg, func(string) string { return "" }), env.NewLocal("", nil, 5*time.Second))
}

func TestRunSubmits(t *testing.T) {
	srv := fakeProvider(t, []string{
		toolReply("c1", "echo hi; exit 3"),
		textReply("done thinking"),
		toolReply("c2", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT; echo all good"),
	})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 10})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v, want Submitted", exit["exit_status"])
	}
	if exit["submission"] != "all good\n" {
		t.Fatalf("submission = %q, want %q", exit["submission"], "all good\n")
	}
	if a.NCalls != 3 {
		t.Fatalf("n_calls = %d, want 3", a.NCalls)
	}
	if a.Cost <= 0 {
		t.Fatalf("cost was not accumulated: %v", a.Cost)
	}
	// The middle no-tool reply must have produced one corrective user turn.
	corrections := 0
	for _, m := range a.Msgs {
		if m.Role() == "user" && m.Extra()["interrupt_type"] == "FormatError" {
			corrections++
		}
	}
	if corrections != 1 {
		t.Fatalf("format corrections = %d, want 1", corrections)
	}
}

func TestRepeatedFormatError(t *testing.T) {
	srv := fakeProvider(t, []string{textReply("no tools")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 50, MaxConsecutiveFmtErr: 2})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "RepeatedFormatError" {
		t.Fatalf("exit_status = %v, want RepeatedFormatError", exit["exit_status"])
	}
	if a.NCalls != 2 {
		t.Fatalf("n_calls = %d, want 2 (one per allowed format error)", a.NCalls)
	}
}

func TestStepLimit(t *testing.T) {
	srv := fakeProvider(t, []string{toolReply("c", "true")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 3})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "LimitsExceeded" {
		t.Fatalf("exit_status = %v, want LimitsExceeded", exit["exit_status"])
	}
	if a.NCalls != 3 {
		t.Fatalf("n_calls = %d, want 3", a.NCalls)
	}
}

func TestCostLimit(t *testing.T) {
	srv := fakeProvider(t, []string{toolReply("c", "true")})
	defer srv.Close()

	// Each call costs (10*1 + 5*1)/1e6 = 0.000015, so the limit trips after 1.
	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", CostLimit: 0.000001})
	exit := a.Task("do it", nil)

	if exit["exit_status"] != "LimitsExceeded" {
		t.Fatalf("exit_status = %v, want LimitsExceeded", exit["exit_status"])
	}
}

func TestConfirmationRefusal(t *testing.T) {
	srv := fakeProvider(t, []string{toolReply("c", "touch /tmp/heron-must-not-exist")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "confirm", StepLimit: 1})
	a.Confirm = func(commands []string) (bool, string) {
		if len(commands) != 1 {
			t.Fatalf("commands = %v", commands)
		}
		return false, "not allowed"
	}
	exit := a.Task("do it", nil)

	// Refusal continues the loop, which then hits the step limit set below.
	if exit["exit_status"] != "LimitsExceeded" {
		t.Fatalf("exit_status = %v, want LimitsExceeded", exit["exit_status"])
	}
	// Refusal must reach the model as a user turn, not as an executed command.
	found := false
	for _, m := range a.Msgs {
		if m.Role() == "user" && m.Extra()["interrupt_type"] == "UserInterruption" {
			found = true
		}
	}
	if !found {
		t.Fatal("refusal message was not added to the conversation")
	}
	for _, m := range a.Msgs {
		if m.Role() == "tool" {
			t.Fatal("a rejected command was executed")
		}
	}
}

func TestWhitelistSkipsConfirmation(t *testing.T) {
	srv := fakeProvider(t, []string{toolReply("c", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "confirm", StepLimit: 3, WhitelistActions: []string{"echo *"}})
	asked := false
	a.Confirm = func(commands []string) (bool, string) {
		asked = true
		return true, ""
	}
	exit := a.Task("do it", nil)

	if asked {
		t.Fatal("a whitelisted command was confirmed manually")
	}
	if exit["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v, want Submitted", exit["exit_status"])
	}
}

func TestTrajectoryShape(t *testing.T) {
	srv := fakeProvider(t, []string{toolReply("c1", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 3})
	a.Task("do it", nil)
	data := a.Serialize()

	if data["trajectory_format"] != "mini-swe-agent-1.1" {
		t.Fatalf("trajectory_format = %v", data["trajectory_format"])
	}
	info := data["info"].(map[string]any)
	if info["exit_status"] != "Submitted" {
		t.Fatalf("info.exit_status = %v", info["exit_status"])
	}
	stats := info["model_stats"].(map[string]any)
	if stats["api_calls"] != 1 {
		t.Fatalf("api_calls = %v", stats["api_calls"])
	}
	// extra must never leak into the wire copy sent to providers.
	wire := a.Msgs[0].Wire()
	if _, ok := wire["extra"]; ok {
		t.Fatal("Wire() kept the extra key")
	}
}
