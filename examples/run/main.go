// Command run is a minimal example of the heron library: it reads gateway
// settings from environment variables, builds a Task, and prints every event
// to stdout.
//
// Required environment:
//
//	XYLEM_GATEWAY  — base URL of the OpenAI-compatible gateway
//	XYLEM_TOKEN    — device token issued by the gateway
//
// Optional:
//
//	XYLEM_MODEL    — model name (default: "auto")
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/eomecon/heron"
)

func main() {
	gateway := os.Getenv("XYLEM_GATEWAY")
	token := os.Getenv("XYLEM_TOKEN")
	if gateway == "" || token == "" {
		fmt.Fprintln(os.Stderr, "usage: XYLEM_GATEWAY=<url> XYLEM_TOKEN=<token> [XYLEM_MODEL=<name>] go run ./examples/run <instruction>")
		os.Exit(2)
	}

	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: pass an instruction as argument")
		os.Exit(2)
	}
	instruction := args[0]

	model := os.Getenv("XYLEM_MODEL")

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	res, err := heron.Run(ctx, heron.Task{
		Instruction: instruction,
	}, heron.Options{
		Gateway:  gateway,
		Token:    token,
		Model:    model,
		MaxSteps: 30,
		OnEvent: func(e heron.Event) {
			fmt.Printf("[%s] %s\n", e.Kind, e.Detail)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n=== done: %d steps ===\n%s\n", res.Steps, res.Output)
}
