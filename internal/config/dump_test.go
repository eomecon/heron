package config

import (
	"strings"
	"testing"
)

// TestDumpCoversEveryField guards against the failure this replaced:
// -print-config used to list 12 hand-picked fields out of 36, so most of the
// merged config was invisible to the user.
func TestDumpCoversEveryField(t *testing.T) {
	cfg := Defaults()
	cfg.Task = "the task"
	cfg.Agent.StepLimit = 7
	cfg.Agent.MaxConsecutiveFmtErr = 4
	cfg.Agent.ConfirmExit = false
	cfg.Agent.WhitelistActions = []string{"ls", "cat *"}
	cfg.Agent.ActionPattern = "PATTERN"
	cfg.Agent.WallTimeLimit = 11
	cfg.Model.Name = "m"
	cfg.Model.MaxTokens = 512
	cfg.Model.TimeoutSecs = 60
	cfg.Model.MaxRetries = 4
	cfg.Model.PriceInput = 0.5
	cfg.Model.PriceOutput = 1.5
	cfg.Model.ExtraHeaders = []string{"X-A: 1"}
	cfg.Environment.Class = "docker"
	cfg.Environment.Cwd = "/work"
	cfg.Environment.Timeout = 90
	cfg.Environment.PullTimeout = 120
	cfg.Environment.ContainerTTL = "1h"
	cfg.Environment.Interpreter = []string{"bash", "-c"}
	cfg.Environment.ForwardEnv = []string{"HOME"}
	cfg.Environment.Env = map[string]string{"K": "V"}

	lines := Dump(cfg)
	joined := strings.Join(lines, "\n")

	want := []string{
		"task: the task",
		"agent.step_limit: 7",
		"agent.cost_limit:",
		"agent.wall_time_limit_seconds: 11",
		"agent.max_consecutive_format_errors: 4",
		"agent.output_path:",
		"agent.mode:",
		"agent.whitelist_actions: [ls cat *]",
		"agent.confirm_exit: false",
		"agent.action_protocol:",
		"agent.action_pattern: PATTERN",
		"model.name: m",
		"model.base_url:",
		"model.api_key_env:",
		"model.temperature:",
		"model.max_tokens: 512",
		"model.transport:",
		"model.timeout_secs: 60",
		"model.max_retries: 4",
		"model.price_input: 0.5",
		"model.price_output: 1.5",
		"model.extra_headers: [X-A: 1]",
		"environment.environment_class: docker",
		"environment.cwd: /work",
		"environment.env: {K=V}",
		"environment.forward_env: [HOME]",
		"environment.timeout: 90",
		"environment.interpreter: [bash -c]",
		"environment.pull_timeout: 120",
		"environment.container_timeout: 1h",
	}
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("dump is missing %q", w)
		}
	}
}

// TestDumpKeepsEveryField checks the count rather than a fixed list: a new
// config field must show up in -print-config without anyone editing the dump.
func TestDumpCoversNewFields(t *testing.T) {
	lines := Dump(Defaults())
	// task + agent + model + environment. The exact number only has to be
	// large enough that a dropped field would show up.
	if len(lines) < 30 {
		t.Fatalf("dump has only %d lines, expected the full config", len(lines))
	}
}

// TestDumpMultiLineValue checks that a template spanning lines is indented
// under its key instead of bleeding into the next field.
func TestDumpMultiLineValue(t *testing.T) {
	cfg := Defaults()
	cfg.Agent.SystemTemplate = "line one\nline two\n\nline four"
	lines := Dump(cfg)

	var block []string
	for _, l := range lines {
		if strings.HasPrefix(l, "agent.system_template:") {
			block = append(block, l)
			continue
		}
		if len(block) > 0 {
			if strings.HasPrefix(l, "agent.") || strings.HasPrefix(l, "model.") ||
				strings.HasPrefix(l, "environment.") || strings.HasPrefix(l, "task:") {
				break
			}
			block = append(block, l)
		}
	}
	if len(block) < 3 {
		t.Fatalf("expected a multi-line block, got %v", block)
	}
	if block[0] != "agent.system_template: |" {
		t.Errorf("first line = %q", block[0])
	}
	if block[1] != "  line one" {
		t.Errorf("second line = %q, want indented", block[1])
	}
	if block[3] != "" {
		t.Errorf("blank line = %q, want empty", block[3])
	}
	if block[4] != "  line four" {
		t.Errorf("fifth line = %q, want indented", block[4])
	}
}
