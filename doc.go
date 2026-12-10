// Package heron runs an agent loop behind a gateway: send a model request,
// execute the actions it returns, feed the results back, repeat until the
// task submits. The only runtime dependency is the heron module itself
// (github.com/eomecon/heron); no vendor SDK is required.
//
// # Minimal usage
//
// The default client talks to any OpenAI-compatible gateway. Options carries
// the gateway address and a token; no vendor API key lives in Options — the
// secret stays on the gateway side.
//
//	res, err := heron.Run(ctx, heron.Task{Instruction: "add a README"},
//	    heron.Options{
//	        Gateway:  "https://gw.example.com/v1",
//	        Token:    "device-token",
//	        MaxSteps: 20,
//	    })
//
// # Injecting a custom client
//
// Implement the Client interface and pass it via Options.Client. When Client
// is set, Gateway, Token and Model are all ignored.
//
//	type MyClient struct{}
//
//	func (MyClient) Query(msgs []heron.Message) (heron.Message, error) {
//	    // call your own model, return a heron.Message
//	}
//
//	res, err := heron.Run(ctx, task, heron.Options{Client: MyClient{}, MaxSteps: 20})
//
// # Wire contract for tool calls
//
// If the custom client's reply should trigger command execution, tool_calls
// must appear at the top level of the returned Message, in OpenAI shape,
// with arguments as a JSON-encoded string:
//
//	heron.Message{
//	    "role": "assistant",
//	    "tool_calls": []any{map[string]any{
//	        "id":   "call_1",
//	        "type": "function",
//	        "function": map[string]any{
//	            "name":      "bash",
//	            "arguments": "{\"command\":\"ls\"}",
//	        },
//	    }},
//	}
//
// Any other shape — tool_calls nested under a different key, arguments as a
// map instead of a JSON string — will not be recognized. The loop will skip
// command execution and end the run with an error.
package heron
