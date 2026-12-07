package env

import "testing"
import "time"

func TestExecuteCapturesOutputAndCode(t *testing.T) {
	l := NewLocal("", nil, 5*time.Second)
	out := l.Execute(map[string]any{"command": "echo hello; echo oops >&2; exit 3"})

	if out.Returncode != 3 {
		t.Fatalf("returncode = %d, want 3", out.Returncode)
	}
	if !contains(out.Output, "hello") || !contains(out.Output, "oops") {
		t.Fatalf("stdout and stderr were not merged: %q", out.Output)
	}
	if out.ExceptionInfo != "" {
		t.Fatalf("unexpected exception_info: %s", out.ExceptionInfo)
	}
}

func TestExecuteTimeout(t *testing.T) {
	l := NewLocal("", nil, 300*time.Millisecond)
	began := time.Now()
	out := l.Execute(map[string]any{"command": "sleep 5"})
	spent := time.Since(began)

	if out.Returncode != -1 {
		t.Fatalf("returncode = %d, want -1", out.Returncode)
	}
	if !contains(out.ExceptionInfo, "timed out") {
		t.Fatalf("exception_info = %q", out.ExceptionInfo)
	}
	if spent > 4*time.Second {
		t.Fatalf("timeout did not cut the command short: %v", spent)
	}
}

func TestExecuteEnvOverride(t *testing.T) {
	l := NewLocal("", map[string]string{"HERON_PROBE": "on"}, 5*time.Second)
	out := l.Execute(map[string]any{"command": "echo $HERON_PROBE"})
	if trim(out.Output) != "on" {
		t.Fatalf("env was not injected: %q", out.Output)
	}
}

func TestExecuteCwd(t *testing.T) {
	l := NewLocal("/tmp", nil, 5*time.Second)
	out := l.Execute(map[string]any{"command": "pwd"})
	if !contains(out.Output, "/tmp") {
		t.Fatalf("cwd was not honored: %q", out.Output)
	}
}

func TestCheckFinished(t *testing.T) {
	cases := []struct {
		name     string
		out      Output
		wantSub  string
		wantDone bool
	}{
		{"marker only", Output{Output: "COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\n", Returncode: 0}, "", true},
		{"with body", Output{Output: "COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\nall done\n", Returncode: 0}, "all done\n", true},
		{"not first line", Output{Output: "noise\nCOMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\n", Returncode: 0}, "", false},
		{"nonzero exit", Output{Output: "COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\n", Returncode: 1}, "", false},
		{"absent", Output{Output: "hi\n", Returncode: 0}, "", false},
	}
	for _, c := range cases {
		sub, done := CheckFinished(c.out)
		if done != c.wantDone || sub != c.wantSub {
			t.Fatalf("%s: got (%q, %v), want (%q, %v)", c.name, sub, done, c.wantSub, c.wantDone)
		}
	}
}

func TestTemplateVarsExposeCwd(t *testing.T) {
	l := NewLocal("/tmp", nil, time.Second)
	vars := l.TemplateVars()
	if vars["cwd"] != "/tmp" {
		t.Fatalf("cwd = %v", vars["cwd"])
	}
	if vars["system"] == "" {
		t.Fatal("system was empty")
	}
}

func contains(s, sub string) bool {
	for i := 0; i < len(s) - len(sub) + 1; i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func trim(s string) string {
	began, ended := 0, len(s)
	for began < ended {
		c := s[began]
		if c != ' ' && c != '\n' && c != '\t' && c != '\r' {
			break
		}
		began++
	}
	for ended > began {
		c := s[ended-1]
		if c != ' ' && c != '\n' && c != '\t' && c != '\r' {
			break
		}
		ended--
	}
	return s[began:ended]
}