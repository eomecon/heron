package config

import "os"
import "path/filepath"
import "strings"
import "testing"

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("writing %s: %v", p, err)
	}
	return p
}

func TestDefaults(t *testing.T) {
	cfg := Defaults()
	if cfg.Agent.CostLimit != 3.0 {
		t.Fatalf("cost_limit = %v", cfg.Agent.CostLimit)
	}
	if cfg.Agent.Mode != "confirm" {
		t.Fatalf("mode = %q", cfg.Agent.Mode)
	}
	if cfg.Model.TimeoutSecs != 180 {
		t.Fatalf("timeout_secs = %d", cfg.Model.TimeoutSecs)
	}
}

func TestLoadLayering(t *testing.T) {
	base := writeTemp(t, "base.yaml", `agent:
  step_limit: 10
  cost_limit: 1.5
model:
  name: first
  temperature: 0.1
`)
	over := writeTemp(t, "over.yaml", `agent:
  step_limit: 20
model:
  name: second
`)
	cfg, err := Load([]string{base, over}, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Agent.StepLimit != 20 {
		t.Fatalf("step_limit = %d, want 20 (later file wins)", cfg.Agent.StepLimit)
	}
	if cfg.Agent.CostLimit != 1.5 {
		t.Fatalf("cost_limit = %v, want 1.5 (kept from the first file)", cfg.Agent.CostLimit)
	}
	if cfg.Model.Name != "second" {
		t.Fatalf("model.name = %q, want second", cfg.Model.Name)
	}
	if cfg.Model.Temperature != 0.1 {
		t.Fatalf("temperature = %v, want 0.1", cfg.Model.Temperature)
	}
}

func TestOverrides(t *testing.T) {
	p := writeTemp(t, "c.yaml", "agent:\n  step_limit: 1\n")
	cfg, err := Load([]string{p}, []string{
		"agent.step_limit=7",
		"agent.cost_limit=2.25",
		"model.temperature=0.5",
		"model.name=deepseek-chat",
		"environment.timeout=45",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Agent.StepLimit != 7 {
		t.Fatalf("step_limit = %d", cfg.Agent.StepLimit)
	}
	if cfg.Agent.CostLimit != 2.25 {
		t.Fatalf("cost_limit = %v", cfg.Agent.CostLimit)
	}
	if cfg.Model.Temperature != 0.5 {
		t.Fatalf("temperature = %v", cfg.Model.Temperature)
	}
	if cfg.Model.Name != "deepseek-chat" {
		t.Fatalf("model.name = %q", cfg.Model.Name)
	}
	if cfg.Environment.Timeout != 45 {
		t.Fatalf("environment.timeout = %d", cfg.Environment.Timeout)
	}
}

func TestOverrideRejectsBadInput(t *testing.T) {
	if _, err := Load(nil, []string{"no_equals_sign"}); err == nil {
		t.Fatal("expected an error for a missing '='")
	}
	if _, err := Load(nil, []string{"agent.step_limit=abc"}); err == nil {
		t.Fatal("expected an error for a non-numeric int")
	}
	if _, err := Load(nil, []string{"nope.key=1"}); err == nil {
		t.Fatal("expected an error for an unknown key")
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load([]string{"/nonexistent/heron.yaml"}, nil); err == nil {
		t.Fatal("expected an error for a missing config file")
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	p := writeTemp(t, "bad.yaml", "agent:\n  step_limitt: 5\n")
	if _, err := Load([]string{p}, nil); err == nil {
		t.Fatal("expected strict parsing to reject an unknown field")
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	cfg, err := Load(nil, []string{
		"environment.environment_class=docker",
		"environment.cwd=/testbed",
		"environment.interpreter=sh -c",
		"environment.pull_timeout=600",
		"environment.container_timeout=1h",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Environment.Class != "docker" {
		t.Fatalf("class = %q", cfg.Environment.Class)
	}
	if cfg.Environment.Cwd != "/testbed" {
		t.Fatalf("cwd = %q", cfg.Environment.Cwd)
	}
	if len(cfg.Environment.Interpreter) != 2 || cfg.Environment.Interpreter[0] != "sh" {
		t.Fatalf("interpreter = %#v", cfg.Environment.Interpreter)
	}
	if cfg.Environment.PullTimeout != 600 {
		t.Fatalf("pull_timeout = %d", cfg.Environment.PullTimeout)
	}
	if cfg.Environment.ContainerTTL != "1h" {
		t.Fatalf("container_timeout = %q", cfg.Environment.ContainerTTL)
	}
}

func TestEnvironmentOverrideRejectsEmptyInterpreter(t *testing.T) {
	if _, err := Load(nil, []string{"environment.interpreter=   "}); err == nil {
		t.Fatal("expected an error for an empty interpreter")
	}
}

func TestSwebenchConfigLoads(t *testing.T) {
	// The shipped batch config must parse strictly, or every bench run fails
	// at startup with a confusing yaml error.
	cfg, err := Load([]string{"../../config/swebench.yaml"}, nil)
	if err != nil {
		t.Fatalf("Load config/swebench.yaml: %v", err)
	}
	if cfg.Environment.Class != "docker" {
		t.Fatalf("class = %q", cfg.Environment.Class)
	}
	if cfg.Environment.Cwd != "/testbed" {
		t.Fatalf("cwd = %q", cfg.Environment.Cwd)
	}
	if !strings.Contains(cfg.Agent.InstanceTemplate, "{{problem_statement}}") {
		t.Fatal("the instance template lost its placeholder")
	}
	if cfg.Agent.StepLimit != 250 {
		t.Fatalf("step_limit = %d", cfg.Agent.StepLimit)
	}
}
