package bench

import "github.com/eomecon/heron/internal/jsonx"
import "fmt"
import "net/http"
import "net/http/httptest"
import "os"
import "path/filepath"
import "sync/atomic"
import "testing"
import "github.com/eomecon/heron/internal/config"
import "github.com/eomecon/heron/internal/env"

// benchProvider answers every request with one bash call, then a submit.
func benchProvider(t *testing.T) *httptest.Server {
	t.Helper()
	var n int64
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		jsonx.NewDecoder(r.Body).Decode(&body)
		i := atomic.AddInt64(&n, 1)
		w.Header().Set("Content-Type", "application/json")
		cmd := "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT; echo ''"
		if i == 1 {
			cmd = "true"
		}
		args, _ := jsonx.Marshal(map[string]string{"command": cmd})
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"working","tool_calls":[{"id":"c%d","type":"function","function":{"name":"bash","arguments":%q}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`, i, string(args))
	}))
}

func writeInstances(t *testing.T, ids ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inst.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	defer f.Close()
	for _, id := range ids {
		row, _ := jsonx.Marshal(map[string]any{
			"instance_id":       id,
			"repo":              "r/r",
			"base_commit":       "abc",
			"problem_statement": "fix " + id,
		})
		f.WriteString(string(row) + "\n")
	}
	return p
}

func benchConfig(url string) config.Config {
	cfg := config.Defaults()
	cfg.Agent.SystemTemplate = "sys"
	cfg.Agent.InstanceTemplate = "task {{instance_id}} in {{repo}}: {{problem_statement}}"
	cfg.Agent.FormatErrorTemplate = "bad: {{error}}"
	cfg.Agent.StepLimit = 4
	cfg.Agent.CostLimit = 1
	cfg.Agent.Mode = "yolo"
	cfg.Agent.MaxConsecutiveFmtErr = 3
	cfg.Environment.Class = "local"
	cfg.Environment.Timeout = 10
	cfg.Model.Name = "fake"
	cfg.Model.BaseURL = url
	cfg.Model.APIKey = "k"
	cfg.Model.TimeoutSecs = 10
	cfg.Model.MaxRetries = 1
	cfg.Model.PriceInput = 1
	cfg.Model.PriceOutput = 1
	return cfg
}

func TestRunnerProcessesEveryInstance(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, err := NewStore(outDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}

	src := writeInstances(t, "a__a-1", "b__b-2")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 2, OutputDir: outDir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(outDir, "preds.json"))
	if err != nil {
		t.Fatalf("reading preds: %v", err)
	}
	var preds map[string]Pred
	jsonx.Unmarshal(raw, &preds)
	if len(preds) != 2 {
		t.Fatalf("predictions = %d, want 2", len(preds))
	}
	for id, p := range preds {
		if p.InstanceID != id {
			t.Fatalf("%s: instance_id = %q", id, p.InstanceID)
		}
		if p.ModelNameOrPath != "fake" {
			t.Fatalf("%s: model = %q", id, p.ModelNameOrPath)
		}
	}
}

func TestRunnerWritesTrajectories(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}

	src := writeInstances(t, "a__a-1")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 1, OutputDir: outDir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	traj := filepath.Join(outDir, "a__a-1", "a__a-1.traj.json")
	raw, err := os.ReadFile(traj)
	if err != nil {
		t.Fatalf("reading trajectory: %v", err)
	}
	var data map[string]any
	jsonx.Unmarshal(raw, &data)
	if data["trajectory_format"] != "mini-swe-agent-1.1" {
		t.Fatalf("format = %v", data["trajectory_format"])
	}
	info := data["info"].(map[string]any)
	if info["exit_status"] != "Submitted" {
		t.Fatalf("exit_status = %v", info["exit_status"])
	}
}

func TestRunnerInjectsInstanceVariables(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}

	src := writeInstances(t, "a__a-1")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 1, OutputDir: outDir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(outDir, "a__a-1", "a__a-1.traj.json"))
	var data map[string]any
	jsonx.Unmarshal(raw, &data)
	user := data["messages"].([]any)[1].(map[string]any)["content"].(string)
	if !contains(user, "task a__a-1 in r/r: fix a__a-1") {
		t.Fatalf("instance fields were not substituted: %q", user)
	}
}

func TestRunnerSkipsExisting(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	store.SavePred(Pred{InstanceID: "a__a-1", ModelPatch: "done"})

	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}
	src := writeInstances(t, "a__a-1", "b__b-2")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 1, OutputDir: outDir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// The existing prediction must survive untouched, and only b is added.
	raw, _ := os.ReadFile(filepath.Join(outDir, "preds.json"))
	var preds map[string]Pred
	jsonx.Unmarshal(raw, &preds)
	if preds["a__a-1"].ModelPatch != "done" {
		t.Fatalf("existing patch was overwritten: %q", preds["a__a-1"].ModelPatch)
	}
	if len(preds) != 2 {
		t.Fatalf("predictions = %d", len(preds))
	}
}

func TestRunnerRedoExisting(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	store.SavePred(Pred{InstanceID: "a__a-1", ModelPatch: "stale"})

	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}
	src := writeInstances(t, "a__a-1")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 1, OutputDir: outDir, RedoExisting: true}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(outDir, "preds.json"))
	var preds map[string]Pred
	jsonx.Unmarshal(raw, &preds)
	if preds["a__a-1"].ModelPatch == "stale" {
		t.Fatal("--redo-existing did not rerun the instance")
	}
}

func TestRunnerEmptySelection(t *testing.T) {
	srv := benchProvider(t)
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	r := &Runner{Cfg: benchConfig(srv.URL), Store: store, Shutdown: make(chan struct{})}

	src := writeInstances(t, "a__a-1")
	if err := r.Run(Options{Source: src, Split: "dev", Filter: "^nomatch", OutputDir: outDir}); err != nil {
		t.Fatalf("Run with an empty selection must succeed: %v", err)
	}
	if len(store.Done()) != 0 {
		t.Fatal("an empty selection produced predictions")
	}
}

func TestRunnerHandlesBrokenInstance(t *testing.T) {
	// A provider that always errors: the instance must end with an error
	// status and still produce a preds row, or the batch output is unusable.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, `{"error":"boom"}`)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	store, _ := NewStore(outDir)
	cfg := benchConfig(srv.URL)
	cfg.Model.MaxRetries = 1
	r := &Runner{Cfg: cfg, Store: store, Shutdown: make(chan struct{})}

	src := writeInstances(t, "a__a-1")
	if err := r.Run(Options{Source: src, Split: "dev", Workers: 1, OutputDir: outDir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(outDir, "preds.json"))
	var preds map[string]Pred
	jsonx.Unmarshal(raw, &preds)
	if len(preds) != 1 {
		t.Fatalf("a failed instance produced no prediction row")
	}
	if preds["a__a-1"].ModelPatch != "" {
		t.Fatalf("patch = %q, want empty", preds["a__a-1"].ModelPatch)
	}
}

var _ = env.NewLocal
