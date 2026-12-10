// Package heron runs one agent task: a model that answers with bash commands,
// a local environment that executes them, and a loop that ties the two
// together until the task submits.
//
// It is the library surface over internal/agent; the loop itself is not
// duplicated here. The CLI in cmd/heron does not use this package yet.
//
//	res, err := heron.Run(ctx, heron.Task{Instruction: "add a README", Workdir: dir},
//	    heron.Options{Gateway: gw, Token: tok, Model: name, MaxSteps: 20})
package heron

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eomecon/heron/internal/agent"
	"github.com/eomecon/heron/internal/env"
	"github.com/eomecon/heron/internal/model"
	"github.com/eomecon/heron/internal/msg"
	"github.com/eomecon/heron/internal/prompt"
)

// Task is one unit of work.
type Task struct {
	// Instruction is what the agent should do. Required.
	Instruction string
	// Workdir is where the agent's bash commands run. Empty means the
	// working directory of the calling process.
	Workdir string
}

// Client is the transport contract: send one conversation, get one reply.
// It is the Query half of internal/model's clients, so *model.Chat and
// *model.Responses satisfy it as they are.
type Client interface {
	Query(msgs []msg.Message) (msg.Message, error)
}

// Event is one observation handed to Options.OnEvent.
//
// Kind is the role of the message the loop just recorded: "assistant" carries
// the model's text followed by one "$ <command>" line per requested command,
// "tool" carries the command output, "system" and "user" carry the rendered
// prompts, "exit" carries the exit status. A final event of Kind "done"
// summarizes the run as "status=<exit status> steps=<model calls> cost=<USD>".
type Event struct {
	Kind   string
	Detail string
}

// Options configures one run.
type Options struct {
	// Gateway is the base URL of the gateway's OpenAI-compatible API, used
	// only when Client is nil.
	Gateway string
	// Token is the device token the gateway issued. The default client sends
	// it as its bearer credential; nothing else reads it.
	Token string
	// Model is the model name the default client asks the gateway for, used
	// only when Client is nil.
	Model string
	// Client is the transport to use. nil means build the default client
	// from Gateway, Token and Model.
	Client Client
	// MaxSteps caps the number of model calls. Must be greater than 0: a
	// library run is never unbounded.
	MaxSteps int
	// OnEvent observes every message of the run, plus a final "done" event.
	// nil disables events.
	OnEvent func(Event)
}

// Result is what a finished run returns.
type Result struct {
	// Output is the submission the agent finished with.
	Output string
	// Steps is the number of model calls the run made.
	Steps int
}

const (
	// statusSubmitted is the exit status the loop reports when the agent
	// submitted; every other status is a failure.
	statusSubmitted = "Submitted"
	// defaultCommandTimeout bounds one bash command, like the CLI's default.
	defaultCommandTimeout = 30 * time.Second
	// defaultMaxConsecutiveFmtErr is how many unusable replies in a row end
	// the run, like the CLI's default.
	defaultMaxConsecutiveFmtErr = 3
)

// Run executes one task to completion and returns its submission.
//
// A run that ends for any reason other than a submission (step limit,
// repeated format errors, transport failure) returns an error naming the
// exit status. Invalid arguments return an error before anything runs.
//
// Canceling ctx makes Run return an error wrapping ctx.Err(). The step in
// flight still finishes in the background, then the loop stops at its next
// model call, so OnEvent can still fire for that step after Run has returned.
func Run(ctx context.Context, t Task, o Options) (*Result, error) {
	if err := validate(t, o); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("heron: run not started: %w", err)
	}

	client := o.Client
	if client == nil {
		// The gateway token is the only credential; no environment variable
		// is consulted, so Options alone decides what the run can reach.
		client = model.NewChat(model.Config{
			Name:    o.Model,
			BaseURL: o.Gateway,
			APIKey:  o.Token,
		}, func(string) string { return "" })
	}

	a := agent.New(agent.Settings{
		SystemTemplate:       prompt.DefaultSystem,
		InstanceTemplate:     prompt.DefaultInstance,
		FormatErrorTemplate:  prompt.FormatErrorTemplate,
		StepLimit:            o.MaxSteps,
		MaxConsecutiveFmtErr: defaultMaxConsecutiveFmtErr,
		// "yolo" is the non-interactive mode: no confirmation hook is
		// installed, so nothing can block on a human.
		Mode:           "yolo",
		ActionProtocol: "toolcall",
	}, ctxModel{ctx: ctx, Client: client}, env.NewLocal(t.Workdir, nil, defaultCommandTimeout))
	if o.OnEvent != nil {
		a.OnMessage = func(m msg.Message) {
			o.OnEvent(Event{Kind: m.Role(), Detail: detailOf(m)})
		}
	}

	// The loop has no context parameter, so it runs in the background and
	// ctxModel stops it at the next model call once ctx is canceled.
	exited := make(chan map[string]any, 1)
	go func() { exited <- a.Task(t.Instruction, nil) }()

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("heron: run aborted: %w", ctx.Err())
	case extra := <-exited:
		status, _ := extra["exit_status"].(string)
		submission, _ := extra["submission"].(string)
		if o.OnEvent != nil {
			o.OnEvent(Event{Kind: "done", Detail: fmt.Sprintf(
				"status=%s steps=%d cost=%.4f", status, a.NCalls, a.Cost)})
		}
		if status != statusSubmitted {
			return nil, fmt.Errorf("heron: run ended with exit status %q after %d model call(s)", status, a.NCalls)
		}
		return &Result{Output: submission, Steps: a.NCalls}, nil
	}
}

// validate reports every problem with the arguments at once, so a caller
// fixes them in one pass instead of one error per run.
func validate(t Task, o Options) error {
	var problems []string
	if strings.TrimSpace(t.Instruction) == "" {
		problems = append(problems, "Task.Instruction is empty")
	}
	if o.Client == nil {
		var missing []string
		for _, f := range []struct{ name, value string }{
			{"Gateway", o.Gateway},
			{"Token", o.Token},
			{"Model", o.Model},
		} {
			if f.value == "" {
				missing = append(missing, "Options."+f.name)
			}
		}
		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf(
				"Options.Client is nil and %s is empty, so there is no way to reach a model (inject Options.Client, or set Gateway, Token and Model)",
				strings.Join(missing, ", ")))
		}
	}
	if o.MaxSteps <= 0 {
		problems = append(problems, fmt.Sprintf("Options.MaxSteps must be greater than 0, got %d", o.MaxSteps))
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("heron: invalid arguments: %s", strings.Join(problems, "; "))
}

// ctxModel adapts a Client to the loop's Model contract. The three methods
// beyond Query only feed prompt templates and the trajectory.
type ctxModel struct {
	Client
	ctx context.Context
}

// Query refuses the call once ctx is canceled, which makes the loop exit at
// its next model call instead of running on unattended.
func (c ctxModel) Query(msgs []msg.Message) (msg.Message, error) {
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}
	return c.Client.Query(msgs)
}

// Name returns the wrapped client's model name when it has one, as
// internal/model's clients do.
func (c ctxModel) Name() string {
	if namer, ok := c.Client.(interface{ Name() string }); ok {
		return namer.Name()
	}
	return ""
}

// TemplateVars offers the same slots to the prompt templates that
// internal/model's clients do.
func (c ctxModel) TemplateVars() map[string]any {
	return map[string]any{
		"model_name": c.Name(),
		"model_cost": 0.0,
	}
}

// Serialize records the wrapped client's own description when it has one,
// so the default client's trajectory keeps its model settings.
func (c ctxModel) Serialize() map[string]any {
	if s, ok := c.Client.(interface{ Serialize() map[string]any }); ok {
		return s.Serialize()
	}
	return map[string]any{
		"info": map[string]any{
			"config":     map[string]any{"model_type": "heron.Client"},
			"model_type": "heron.Client",
		},
	}
}

// detailOf renders one message for Event.Detail, without the CLI's colors.
func detailOf(m msg.Message) string {
	switch m.Role() {
	case "assistant":
		lines := []string{}
		if text := m.ContentString(); text != "" {
			lines = append(lines, text)
		}
		actions, _ := m.Extra()["actions"].([]map[string]any)
		for _, act := range actions {
			cmd, _ := act["command"].(string)
			lines = append(lines, "$ "+cmd)
		}
		return strings.Join(lines, "\n")
	case "tool", "user":
		if raw, ok := m.Extra()["raw_output"].(string); ok {
			return raw
		}
		return m.ContentString()
	case "exit":
		status, _ := m.Extra()["exit_status"].(string)
		return status
	}
	return m.ContentString()
}
