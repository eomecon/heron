package flow

import (
	"errors"
	"fmt"
	"testing"
)

// TestIsFormatErrorUnwraps covers the case where a format error travels
// wrapped: a plain type assertion would miss it and the agent loop would
// treat a parse failure as an ordinary error.
func TestIsFormatErrorUnwraps(t *testing.T) {
	fe := &FormatError{&InterruptAgentFlow{Messages: []map[string]any{{"role": "assistant"}}}}

	if !IsFormatError(fe) {
		t.Fatal("a bare format error must be recognized")
	}
	// Wrap through the error interface: Go requires %w to take an interface
	// value (or a non-pointer error type), not a concrete pointer.
	var asError error = fe
	wrapped := fmt.Errorf("calling the model: %w", asError)
	if !IsFormatError(wrapped) {
		t.Fatal("a wrapped format error must be recognized")
	}
	if IsFormatError(errors.New("something else")) {
		t.Fatal("an unrelated error must not be treated as a format error")
	}
}

// TestMessagesOfUnwraps checks that the messages survive wrapping, which is
// what lets the agent loop re-read the model's own output after a parse
// failure.
func TestMessagesOfUnwraps(t *testing.T) {
	msgs := []map[string]any{{"role": "assistant", "content": "partial"}}
	fe := &FormatError{&InterruptAgentFlow{Messages: msgs}}

	got := MessagesOf(fe)
	if len(got) != 1 || got[0]["content"] != "partial" {
		t.Fatalf("bare format error: got %v", got)
	}

	wrapped := fmt.Errorf("step failed: %w", error(fe))
	got = MessagesOf(wrapped)
	if len(got) != 1 || got[0]["content"] != "partial" {
		t.Fatalf("wrapped format error: got %v", got)
	}
}

// TestMessagesOfEachInterrupt checks every interrupt type carries its
// messages, bare and wrapped.
func TestMessagesOfEachInterrupt(t *testing.T) {
	msgs := []map[string]any{{"role": "assistant", "content": "x"}}

	cases := []error{
		&Submitted{&InterruptAgentFlow{Messages: msgs}, "patch"},
		&LimitsExceeded{&InterruptAgentFlow{Messages: msgs}},
		&TimeExceeded{&InterruptAgentFlow{Messages: msgs}},
		&UserInterruption{&InterruptAgentFlow{Messages: msgs}},
		&FormatError{&InterruptAgentFlow{Messages: msgs}},
		&InterruptAgentFlow{Messages: msgs},
	}
	for i, c := range cases {
		got := MessagesOf(c)
		if len(got) != 1 {
			t.Fatalf("case %d: bare: got %d messages, want 1", i, len(got))
		}
		got = MessagesOf(fmt.Errorf("wrapped: %w", c))
		if len(got) != 1 {
			t.Fatalf("case %d: wrapped: got %d messages, want 1", i, len(got))
		}
	}

	if got := MessagesOf(errors.New("not an interrupt")); got != nil {
		t.Fatalf("an unrelated error must yield nil, got %v", got)
	}
}
