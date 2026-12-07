package bench

import "github.com/eomecon/heron/internal/jsonx"
import "os"
import "path/filepath"
import "testing"
import "github.com/eomecon/heron/internal/dataset"

func TestStoreSavePredMerges(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := s.SavePred(Pred{InstanceID: "a-1", ModelPatch: "p1"}); err != nil {
		t.Fatalf("SavePred: %v", err)
	}
	if err := s.SavePred(Pred{InstanceID: "b-2", ModelPatch: "p2"}); err != nil {
		t.Fatalf("SavePred: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "preds.json"))
	if err != nil {
		t.Fatalf("reading preds: %v", err)
	}
	var got map[string]Pred
	if e := jsonx.Unmarshal(raw, &got); e != nil {
		t.Fatalf("parsing preds: %v", e)
	}
	// Both rows must survive: a second save must not truncate the first.
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got["a-1"].ModelPatch != "p1" || got["b-2"].ModelPatch != "p2" {
		t.Fatalf("bad rows: %#v", got)
	}
}

func TestStoreOverwritesSameInstance(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	s.SavePred(Pred{InstanceID: "a-1", ModelPatch: "old"})
	s.SavePred(Pred{InstanceID: "a-1", ModelPatch: "new"})
	done := s.Done()
	if !done["a-1"] {
		t.Fatal("instance was not marked done")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "preds.json"))
	var got map[string]Pred
	jsonx.Unmarshal(raw, &got)
	if got["a-1"].ModelPatch != "new" {
		t.Fatalf("patch = %q, want new", got["a-1"].ModelPatch)
	}
}

func TestStorePrepareClearsStaleState(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	s.SavePred(Pred{InstanceID: "a-1", ModelPatch: "stale"})

	instDir := s.InstanceDir("a-1")
	os.MkdirAll(instDir, 0o755)
	traj := filepath.Join(instDir, "a-1.traj.json")
	os.WriteFile(traj, []byte("{}"), 0o644)

	if err := s.Prepare("a-1"); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	// A rerun must not leave the old prediction or trajectory behind.
	if s.Done()["a-1"] {
		t.Fatal("the stale prediction survived Prepare")
	}
	if _, err := os.Stat(traj); !os.IsNotExist(err) {
		t.Fatal("the stale trajectory survived Prepare")
	}
}

func TestStoreStatusTally(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	s.RecordStatus("a", "Submitted")
	s.RecordStatus("b", "Submitted")
	s.RecordStatus("c", "LimitsExceeded")
	s.RecordStatus("d", "")

	report := s.Report()
	if !contains(report, "Submitted: 2") {
		t.Fatalf("report = %q", report)
	}
	if !contains(report, "LimitsExceeded: 1") {
		t.Fatalf("report = %q", report)
	}
	// An empty status is recorded as "None", not dropped.
	if !contains(report, "None: 1") {
		t.Fatalf("report = %q", report)
	}
}

func TestStoreWriteReport(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	s.RecordStatus("a", "Submitted")
	if err := s.WriteReport("exit.json"); err != nil {
		t.Fatalf("WriteReport: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "exit.json"))
	if err != nil {
		t.Fatalf("reading report: %v", err)
	}
	var got map[string]any
	jsonx.Unmarshal(raw, &got)
	if got["completed"].(float64) != 1 {
		t.Fatalf("completed = %v", got["completed"])
	}
}

func TestStoreRequiresDir(t *testing.T) {
	if _, err := NewStore(""); err == nil {
		t.Fatal("expected an error for an empty output dir")
	}
}

func TestStoreSanitizesInstanceID(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	got := s.InstanceDir("../../etc/passwd")
	if contains(got, "..") {
		t.Fatalf("path traversal survived: %q", got)
	}
}

func TestFilterDone(t *testing.T) {
	insts := []dataset.Instance{{InstanceID: "a"}, {InstanceID: "b"}, {InstanceID: "c"}}
	got := FilterDone(insts, map[string]bool{"b": true})
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	for _, inst := range got {
		if inst.InstanceID == "b" {
			t.Fatal("a finished instance was not filtered")
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i < len(s)-len(sub)+1; i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
