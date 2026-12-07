package bench

import "github.com/eomecon/heron/internal/jsonx"
import "errors"
import "os"
import "path/filepath"
import "sort"
import "strconv"
import "strings"
import "sync"
import "github.com/eomecon/heron/internal/dataset"

// Pred is one row of preds.json, in the format SWE-bench's harness reads.
type Pred struct {
	ModelNameOrPath string `json:"model_name_or_path"`
	InstanceID      string `json:"instance_id"`
	ModelPatch      string `json:"model_patch"`
}

// Store owns the on-disk run: one directory per instance, a shared preds.json,
// and an exit-status report. It is concurrency-safe because workers share it.
type Store struct {
	Dir      string
	mu       sync.Mutex
	Statuses map[string][]string
	order    []string
}

// NewStore prepares the output directory.
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("bench: no output directory given")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, errors.New("creating " + dir + ": " + err.Error())
	}
	return &Store{Dir: dir, Statuses: map[string][]string{}}, nil
}

// InstanceDir is where one instance's trajectory and artifacts live.
func (s *Store) InstanceDir(instanceID string) string {
	return filepath.Join(s.Dir, sanitize(instanceID))
}

// Prepare clears stale state for one instance before a run. Without this a
// rerun can leave a previous trajectory next to a fresh preds row.
func (s *Store) Prepare(instanceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.InstanceDir(instanceID), 0o755); err != nil {
		return err
	}
	if err := s.removePredLocked(instanceID); err != nil {
		return err
	}
	traj := filepath.Join(s.InstanceDir(instanceID), sanitize(instanceID)+".traj.json")
	if err := os.Remove(traj); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SavePred records one result. Results are merged, never truncated, so a
// partial run still produces a usable preds.json.
func (s *Store) SavePred(p Pred) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readPredsLocked()
	if err != nil {
		return err
	}
	all[p.InstanceID] = p
	return s.writePredsLocked(all)
}

func (s *Store) removePredLocked(instanceID string) error {
	all, err := s.readPredsLocked()
	if err != nil {
		return err
	}
	if _, ok := all[instanceID]; !ok {
		return nil
	}
	delete(all, instanceID)
	return s.writePredsLocked(all)
}

func (s *Store) predsPath() string {
	return filepath.Join(s.Dir, "preds.json")
}

func (s *Store) readPredsLocked() (map[string]Pred, error) {
	out := map[string]Pred{}
	raw, err := os.ReadFile(s.predsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, errors.New("reading preds.json: " + err.Error())
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return out, nil
	}
	if e := jsonx.Unmarshal(raw, &out); e != nil {
		return out, errors.New("parsing preds.json: " + e.Error())
	}
	return out, nil
}

func (s *Store) writePredsLocked(all map[string]Pred) error {
	// Marshaling a map sorts keys, so the file is stable across runs.
	raw, err := jsonx.MarshalIndent(all, "", "  ")
	if err != nil {
		return errors.New("encoding preds.json: " + err.Error())
	}
	tmp := s.predsPath() + ".tmp"
	if e := os.WriteFile(tmp, raw, 0o644); e != nil {
		return errors.New("writing preds.json: " + e.Error())
	}
	return os.Rename(tmp, s.predsPath())
}

// Done reports which instances already have a prediction.
func (s *Store) Done() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readPredsLocked()
	if err != nil {
		return map[string]bool{}
	}
	out := map[string]bool{}
	for id := range all {
		out[id] = true
	}
	return out
}

// RecordStatus tallies one exit status and returns the running counts.
func (s *Store) RecordStatus(instanceID, status string) map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status == "" {
		status = "None"
	}
	s.Statuses[status] = append(s.Statuses[status], instanceID)
	s.order = append(s.order, instanceID)
	out := map[string]int{}
	for k, v := range s.Statuses {
		out[k] = len(v)
	}
	return out
}

// Report renders the exit-status summary, sorted by count then name.
func (s *Store) Report() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	type row struct {
		status string
		n      int
	}
	rows := make([]row, 0, len(s.Statuses))
	for k, v := range s.Statuses {
		rows = append(rows, row{k, len(v)})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].n != rows[j].n {
			return rows[i].n > rows[j].n
		}
		return rows[i].status < rows[j].status
	})
	b := strings.Builder{}
	for _, r := range rows {
		b.WriteString(r.status + ": " + strconv.Itoa(r.n) + "\n")
		ids := s.Statuses[r.status]
		for i := len(ids) - 1; i >= 0; i-- {
			b.WriteString("  " + ids[i] + "\n")
		}
	}
	return b.String()
}

// WriteReport saves the status tally as JSON next to preds.json.
func (s *Store) WriteReport(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := map[string]any{
		"instances_by_exit_status": s.Statuses,
		"completed":                len(s.order),
	}
	raw, err := jsonx.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Dir, name), raw, 0o644)
}

// sanitize keeps an instance id usable as a directory name.
func sanitize(id string) string {
	return strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(id)
}

// FilterDone drops instances that already have a prediction, mirroring
// upstream's "skip existing" behavior unless --redo-existing is set.
func FilterDone(instances []dataset.Instance, done map[string]bool) []dataset.Instance {
	out := make([]dataset.Instance, 0, len(instances))
	for _, inst := range instances {
		if done[inst.InstanceID] {
			continue
		}
		out = append(out, inst)
	}
	return out
}
