package agent

import (
	"fmt"
	"github.com/eomecon/heron/internal/jsonx"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eomecon/heron/internal/env"
	"github.com/eomecon/heron/internal/model"
	"github.com/eomecon/heron/internal/msg"
)

// BenchmarkAgentLoop measures the overhead of the agent loop with a fake
// provider that responds instantly. This isolates the loop cost from network.
func BenchmarkAgentLoop(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"done","tool_calls":[{"id":"c1","function":{"name":"bash","arguments":"{\"command\":\"echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`)
	}))
	defer srv.Close()

	cfg := model.Config{
		Name:      "fake",
		BaseURL:   srv.URL,
		APIKeyEnv: "FAKE_KEY",
	}
	getenv := func(string) string { return "fake-key" }
	mdl := model.NewChat(cfg, getenv)
	e := env.NewLocal("", nil, 5*time.Second)

	a := New(Settings{
		SystemTemplate:   "You are helpful.",
		InstanceTemplate: "Task: {{task}}",
		Mode:             "yolo",
		StepLimit:        10,
		CostLimit:        100,
	}, mdl, e)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.Msgs = nil
		a.Cost = 0
		a.NCalls = 0
		a.FmtErrors = 0
		a.Task("benchmark task", nil)
	}
}

// BenchmarkConcurrentAgents runs N agents in parallel, each with its own
// fake provider. This measures the concurrency overhead.
func BenchmarkConcurrentAgents(b *testing.B) {
	for _, parallel := range []int{1, 4, 8, 16, 32} {
		b.Run(fmt.Sprintf("workers=%d", parallel), func(b *testing.B) {
			var reqCount atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reqCount.Add(1)
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"choices":[{"message":{"content":"done","tool_calls":[{"id":"c1","function":{"name":"bash","arguments":"{\"command\":\"echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`)
			}))
			defer srv.Close()

			cfg := model.Config{
				Name:      "fake",
				BaseURL:   srv.URL,
				APIKeyEnv: "FAKE_KEY",
			}
			getenv := func(string) string { return "fake-key" }

			b.ResetTimer()
			b.SetParallelism(parallel)
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					mdl := model.NewChat(cfg, getenv)
					e := env.NewLocal("", nil, 5*time.Second)
					a := New(Settings{
						SystemTemplate:   "You are helpful.",
						InstanceTemplate: "Task: {{task}}",
						Mode:             "yolo",
						StepLimit:        10,
						CostLimit:        100,
					}, mdl, e)
					a.Task("benchmark task", nil)
				}
			})
		})
	}
}

// BenchmarkTrajectorySerialize measures the cost of serializing a trajectory
// with a realistic number of messages.
func BenchmarkTrajectorySerialize(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer srv.Close()

	cfg := model.Config{Name: "fake", BaseURL: srv.URL, APIKeyEnv: "FAKE_KEY"}
	getenv := func(string) string { return "fake-key" }
	mdl := model.NewChat(cfg, getenv)
	e := env.NewLocal("", nil, 5*time.Second)
	a := New(Settings{
		SystemTemplate:   "You are helpful.",
		InstanceTemplate: "Task: {{task}}",
		Mode:             "yolo",
	}, mdl, e)

	// Simulate 50 steps of messages
	for i := 0; i < 50; i++ {
		a.add(msg.NewMessage("assistant", fmt.Sprintf("step %d: analyzing code", i), nil))
		a.add(msg.NewMessage("tool", fmt.Sprintf("output of step %d: %s", i, longOutput), nil))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = a.Serialize()
	}
}

// BenchmarkTrajectoryJSON measures JSON serialization of a large trajectory.
func BenchmarkTrajectoryJSON(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer srv.Close()

	cfg := model.Config{Name: "fake", BaseURL: srv.URL, APIKeyEnv: "FAKE_KEY"}
	getenv := func(string) string { return "fake-key" }
	mdl := model.NewChat(cfg, getenv)
	e := env.NewLocal("", nil, 5*time.Second)
	a := New(Settings{
		SystemTemplate:   "You are helpful.",
		InstanceTemplate: "Task: {{task}}",
		Mode:             "yolo",
	}, mdl, e)

	for i := 0; i < 100; i++ {
		a.add(msg.NewMessage("assistant", fmt.Sprintf("step %d", i), nil))
		a.add(msg.NewMessage("tool", longOutput, nil))
	}

	data := a.Serialize()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jsonx.Marshal(data)
	}
}

const longOutput = `diff --git a/src/main.py b/src/main.py
index 1234567..abcdefg 100644
--- a/src/main.py
+++ b/src/main.py
@@ -1,50 +1,55 @@
-import os
-import sys
+import os, sys, json
+from pathlib import Path
 
 def main():
-    print("hello")
+    """Main entry point with improved error handling."""
+    try:
+        config = load_config()
+        result = process(config)
+        print(json.dumps(result))
+    except Exception as e:
+        print(f"Error: {e}", file=sys.stderr)
+        sys.exit(1)
+
+def load_config():
+    path = Path("config.json")
+    if not path.exists():
+        return {}
+    with open(path) as f:
+        return json.load(f)
+
+def process(config):
+    return {"status": "ok", "items": list(range(100))}
`
