package flow

import "github.com/eomecon/heron/internal/msg"

// InterruptAgentFlow is raised to stop the loop after appending messages.
// It maps 1:1 to the sentinel family in mini-swe-agent v2.
type InterruptAgentFlow struct {
	Messages []map[string]any
}

func (e *InterruptAgentFlow) Error() string {
	return "interrupt agent flow"
}

// Submitted means the model finished the task.
type Submitted struct {
	*InterruptAgentFlow
	Submission string
}

// LimitsExceeded means a step/cost budget ran out.
type LimitsExceeded struct {
	*InterruptAgentFlow
}

// TimeExceeded means the wall clock ran out.
type TimeExceeded struct {
	*InterruptAgentFlow
}

// UserInterruption means a human took over.
type UserInterruption struct {
	*InterruptAgentFlow
}

// FormatError means the model output was unusable.
type FormatError struct {
	*InterruptAgentFlow
}

func base(msgs ...map[string]any) *InterruptAgentFlow {
	return &InterruptAgentFlow{Messages: msgs}
}

// exitMessage builds the terminal message. run() reads exit_status and
// submission from extra, so they must live there.
func exitMessage(status string, content string, extra map[string]any) map[string]any {
	e := map[string]any{
		"exit_status": status,
		"submission":  "",
	}
	for k, v := range extra {
		e[k] = v
	}
	return map[string]any{
		"role":    "exit",
		"content": content,
		"extra":   e,
	}
}

// NewSubmitted builds the exit message carrying the final submission.
func NewSubmitted(submission string) error {
	return &Submitted{
		InterruptAgentFlow: base(exitMessage("Submitted", submission, map[string]any{"submission": submission})),
		Submission:         submission,
	}
}

// NewLimitsExceeded reports a step or cost limit hit.
func NewLimitsExceeded(detail string) error {
	return &LimitsExceeded{base(exitMessage("LimitsExceeded", detail, nil))}
}

// NewTimeExceeded reports a wall-clock limit hit.
func NewTimeExceeded(detail string) error {
	return &TimeExceeded{base(exitMessage("TimeExceeded", detail, nil))}
}

// NewUserInterruption reports that a human interrupted the run.
func NewUserInterruption(content string) error {
	return &UserInterruption{base(map[string]any{
		"role":    "user",
		"content": content,
		"extra":   map[string]any{"interrupt_type": "UserInterruption"},
	})}
}

// NewFormatError carries the corrective message sent back to the model.
func NewFormatError(content string) error {
	return &FormatError{base(map[string]any{
		"role":    "user",
		"content": content,
		"extra":   map[string]any{"interrupt_type": "FormatError"},
	})}
}

// NewFormatErrorWith builds a format error whose message is already rendered.
func NewFormatErrorWith(content string) error {
	return &FormatError{base(map[string]any{
		"role":    "user",
		"content": content,
		"extra":   map[string]any{"interrupt_type": "FormatError"},
	})}
}

// NewFormatErrorWithMsg takes a fully-built message, so transports with their
// own message shape (Responses API) can supply it unchanged.
func NewFormatErrorWithMsg(m msg.Message) error {
	return &FormatError{base(map[string]any(m))}
}

// MessagesOf returns the messages attached to an interrupt, or nil.
func MessagesOf(err error) []map[string]any {
	switch e := err.(type) {
	case *Submitted:
		return e.InterruptAgentFlow.Messages
	case *LimitsExceeded:
		return e.InterruptAgentFlow.Messages
	case *TimeExceeded:
		return e.InterruptAgentFlow.Messages
	case *UserInterruption:
		return e.InterruptAgentFlow.Messages
	case *FormatError:
		return e.InterruptAgentFlow.Messages
	case *InterruptAgentFlow:
		return e.Messages
	}
	return nil
}

// IsFormatError reports whether err is a format error.
func IsFormatError(err error) bool {
	_, ok := err.(*FormatError)
	return ok
}
