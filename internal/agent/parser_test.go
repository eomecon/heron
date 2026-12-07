package agent

import "testing"
import "github.com/eomecon/heron/internal/msg"

// TestHumanModeSkipsModel checks that human mode never calls the model and that
// the typed command runs through the normal execute/observe path.
func TestHumanModeSkipsModel(t *testing.T) {
	// A provider that fails loudly if it is contacted at all.
	srv := fakeProvider(t, []string{textReply("the model must not be asked")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "human", StepLimit: 2})
	commands := []string{"echo from-human", ""}
	a.HumanPrompt = func() (string, bool) {
		if len(commands) == 0 {
			return "", false
		}
		c := commands[0]
		commands = commands[1:]
		if c == "" {
			return "", false
		}
		return c, true
	}
	// Confirm must never fire: the human typed the command.
	a.Confirm = func(commands []string) (bool, string) {
		t.Fatal("human mode asked for confirmation")
		return true, ""
	}

	exit := a.Task("unused", nil)

	if a.NCalls != 0 {
		t.Fatalf("n_calls = %d, want 0 (the model must not be queried)", a.NCalls)
	}
	// The command ran, then the empty prompt ended the session. Quitting a
	// human session is reported as a submission so the exit message lands.
	if exit["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v, want Submitted", exit["exit_status"])
	}
	// A human command has no tool_call_id, so its observation is a user turn
	// (upstream does the same); look at the recorded raw_output instead.
	sawTool := false
	for _, m := range a.Msgs {
		if raw, ok := m.Extra()["raw_output"].(string); ok && containsStr(raw, "from-human") {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatal("the human command did not run")
	}
}

func TestTextProtocolInLoop(t *testing.T) {
	reply := "I will check.\n\n```mswea_bash_command\necho COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\n```\n"
	srv := fakeProvider(t, []string{textReply(reply)})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{
		Mode:           "yolo",
		StepLimit:      3,
		ActionProtocol: "text",
	})
	parser, err := NewTextParser("")
	if err != nil {
		t.Fatalf("NewTextParser: %v", err)
	}
	a.Parser = parser

	exit := a.Task("do it", nil)
	if exit["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v, want Submitted", exit["exit_status"])
	}
}

func TestTextProtocolFormatError(t *testing.T) {
	// No fenced block: the text protocol must reject this reply.
	srv := fakeProvider(t, []string{textReply("I am just chatting, no command")})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{
		Mode:                 "yolo",
		StepLimit:            10,
		MaxConsecutiveFmtErr: 2,
		ActionProtocol:       "text",
	})
	parser, _ := NewTextParser("")
	a.Parser = parser

	exit := a.Task("do it", nil)
	if exit["exit_status"] != "RepeatedFormatError" {
		t.Fatalf("exit_status = %v, want RepeatedFormatError", exit["exit_status"])
	}
}

// TestToolcallFailureDoesNotPoisonTrajectory pins the upstream rule that an
// unusable assistant reply is dropped: only the corrective turn is kept.
func TestToolcallFailureDoesNotPoisonTrajectory(t *testing.T) {
	srv := fakeProvider(t, []string{
		textReply("no tool call here"),
		toolReply("c2", "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT"),
	})
	defer srv.Close()

	a := newTestAgent(t, srv.URL, Settings{Mode: "yolo", StepLimit: 5})
	a.Task("do it", nil)

	for _, m := range a.Msgs {
		if m.Role() == "assistant" && containsStr(m.ContentString(), "no tool call here") {
			t.Fatal("the unusable assistant reply is still in the trajectory")
		}
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i < len(s) - len(sub) + 1; i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

var _ = msg.NewMessage