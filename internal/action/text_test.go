package action

import "testing"

func TestTextProtocolHappyPath(t *testing.T) {
	p, err := NewTextProtocol("")
	if err != nil {
		t.Fatalf("NewTextProtocol: %v", err)
	}
	content := "I will look around.\n\n```mswea_bash_command\nls -la\n```\n"
	actions, errMsg, n := p.Parse(content)
	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if n != 1 {
		t.Fatalf("count = %d", n)
	}
	if len(actions) != 1 || actions[0]["command"] != "ls -la" {
		t.Fatalf("actions = %v", actions)
	}
}

func TestTextProtocolRejectsZero(t *testing.T) {
	p, _ := NewTextProtocol("")
	_, errMsg, n := p.Parse("no fenced block here")
	if n != 0 {
		t.Fatalf("count = %d", n)
	}
	if !containsStr(errMsg, "Expected exactly 1 action, found 0") {
		t.Fatalf("message = %q", errMsg)
	}
}

func TestTextProtocolRejectsMany(t *testing.T) {
	p, _ := NewTextProtocol("")
	content := "```mswea_bash_command\nls\n```\n```mswea_bash_command\npwd\n```\n"
	actions, errMsg, n := p.Parse(content)
	if n != 2 {
		t.Fatalf("count = %d", n)
	}
	if actions != nil {
		t.Fatal("ambiguous input must not produce actions")
	}
	if !containsStr(errMsg, "found 2") {
		t.Fatalf("message = %q", errMsg)
	}
}

func TestTextProtocolTrimsWhitespace(t *testing.T) {
	p, _ := NewTextProtocol("")
	content := "```mswea_bash_command\n\n   echo hi   \n\n```"
	actions, errMsg, _ := p.Parse(content)
	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if actions[0]["command"] != "echo hi" {
		t.Fatalf("command = %q", actions[0]["command"])
	}
}

func TestTextProtocolCustomPattern(t *testing.T) {
	p, err := NewTextProtocol(`CMD: (.*)`)
	if err != nil {
		t.Fatalf("NewTextProtocol: %v", err)
	}
	actions, errMsg, _ := p.Parse("CMD: echo custom")
	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if actions[0]["command"] != "echo custom" {
		t.Fatalf("command = %q", actions[0]["command"])
	}
}

func TestTextProtocolBadPattern(t *testing.T) {
	if _, err := NewTextProtocol("([unclosed"); err == nil {
		t.Fatal("expected a compile error for an invalid regex")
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