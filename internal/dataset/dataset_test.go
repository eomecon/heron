package dataset

import "os"
import "path/filepath"
import "testing"

func writeJSONL(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inst.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("writing: %v", err)
	}
	return p
}

func TestLoadJSONL(t *testing.T) {
	p := writeJSONL(t, `{"instance_id":"a__a-1","repo":"a/a","problem_statement":"fix it"}
{"instance_id":"b__b-2","repo":"b/b","problem_statement":"other"}`)
	got, err := Load(p, "dev")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	if got[0].InstanceID != "a__a-1" || got[1].Repo != "b/b" {
		t.Fatalf("bad rows: %#v", got)
	}
}

func TestLoadJSONLRejectsMissingID(t *testing.T) {
	p := writeJSONL(t, `{"repo":"a/a"}`)
	if _, err := Load(p, "dev"); err == nil {
		t.Fatal("expected an error for a row without instance_id")
	}
}

func TestLoadJSONArray(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inst.json")
	os.WriteFile(p, []byte(`[{"instance_id":"x-1"}]`), 0o644)
	got, err := Load(p, "dev")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 1 || got[0].InstanceID != "x-1" {
		t.Fatalf("bad rows: %#v", got)
	}
}

func TestLoadMissingSource(t *testing.T) {
	if _, err := Load("/nonexistent/inst.jsonl", "dev"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestImageNameDerivation(t *testing.T) {
	// Every "__" becomes the magic token: docker names forbid double underscores.
	inst := Instance{InstanceID: "django__django-11099"}
	want := "docker.io/swebench/sweb.eval.x86_64.django_1776_django-11099:latest"
	if got := inst.ImageNameFor(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	inst2 := Instance{InstanceID: "astropy__astropy-12907"}
	if got := inst2.ImageNameFor(); got != "docker.io/swebench/sweb.eval.x86_64.astropy_1776_astropy-12907:latest" {
		t.Fatalf("got %q", got)
	}
	// An explicit image wins.
	inst3 := Instance{InstanceID: "x", ImageName: "custom:1"}
	if inst3.ImageNameFor() != "custom:1" {
		t.Fatal("explicit image_name was ignored")
	}
}

func TestVarsExposeInstanceFields(t *testing.T) {
	inst := Instance{
		InstanceID:       "a__a-1",
		Repo:             "a/a",
		BaseCommit:       "abc123",
		ProblemStatement: "fix the bug",
	}
	v := inst.Vars()
	if v["instance_id"] != "a__a-1" || v["repo"] != "a/a" || v["base_commit"] != "abc123" {
		t.Fatalf("vars = %#v", v)
	}
	if v["problem_statement"] != "fix the bug" {
		t.Fatalf("problem_statement = %v", v["problem_statement"])
	}
}

func mkIDs(ids ...string) []Instance {
	out := make([]Instance, 0, len(ids))
	for _, id := range ids {
		out = append(out, Instance{InstanceID: id})
	}
	return out
}

func TestSelectFilter(t *testing.T) {
	got, err := Select(mkIDs("django__django-1", "astropy__astropy-2", "django__django-3"), "^django", "", "", false)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
}

// TestSelectExprFilter covers the expr-lang filter. It used to be dead: the
// bench command parsed --filter-expr but never handed it to Select, so the
// flag silently selected everything.
func TestSelectExprFilter(t *testing.T) {
	insts := []Instance{
		{InstanceID: "django__django-1", Repo: "django/django", ProblemStatement: "fix a"},
		{InstanceID: "flask__flask-2", Repo: "pallets/flask", ProblemStatement: "fix b"},
		{InstanceID: "django__django-3", Repo: "django/django", ProblemStatement: "fix c"},
	}

	got, err := Select(insts, "", `repo contains "django"`, "", false)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expr filter kept %d instances, want 2", len(got))
	}
	for _, inst := range got {
		if inst.Repo != "django/django" {
			t.Fatalf("expr filter kept %q", inst.Repo)
		}
	}

	// The expression can also read the instance id.
	got, err = Select(insts, "", `instance_id startsWith "flask"`, "", false)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(got) != 1 || got[0].InstanceID != "flask__flask-2" {
		t.Fatalf("instance_id filter: got %v", got)
	}

	// An unknown field matches nothing rather than erroring out, so a typo
	// shows up as an empty selection instead of a crash.
	got, err = Select(insts, "", `nosuchfield == "x"`, "", false)
	if err != nil {
		t.Fatalf("Select with an unknown field: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("unknown field matched %d instances, want 0", len(got))
	}
}

// TestSelectExprFilterBeforeRegex pins the order: expr runs first, then the
// regex filter applies to what is left.
func TestSelectExprFilterBeforeRegex(t *testing.T) {
	insts := []Instance{
		{InstanceID: "django__django-1", Repo: "django/django"},
		{InstanceID: "django__django-3", Repo: "django/django"},
		{InstanceID: "flask__flask-2", Repo: "pallets/flask"},
	}
	got, err := Select(insts, "^django__django-3$", `repo contains "django"`, "", false)
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(got) != 1 || got[0].InstanceID != "django__django-3" {
		t.Fatalf("got %v", got)
	}
}

// TestSelectBadExpr covers the compile error path.
func TestSelectBadExpr(t *testing.T) {
	if _, err := Select(mkIDs("a"), "", "repo contains", "", false); err == nil {
		t.Fatal("expected an expr compile error")
	}
}

func TestSelectSlice(t *testing.T) {
	cases := []struct {
		spec string
		want int
	}{
		{"0:2", 2},
		{"1:", 4},
		{":3", 3},
		{"", 5},
		{"0:99", 5},
	}
	for _, c := range cases {
		got, err := Select(mkIDs("a", "b", "c", "d", "e"), "", "", c.spec, false)
		if err != nil {
			t.Fatalf("%q: %v", c.spec, err)
		}
		if len(got) != c.want {
			t.Fatalf("%q: len = %d, want %d", c.spec, len(got), c.want)
		}
	}
}

func TestSelectBadInput(t *testing.T) {
	if _, err := Select(mkIDs("a"), "[unclosed", "", "", false); err == nil {
		t.Fatal("expected a regex error")
	}
	if _, err := Select(mkIDs("a"), "", "", "x:y", false); err == nil {
		t.Fatal("expected a slice error")
	}
	if _, err := Select(mkIDs("a"), "", "", "3:1", false); err == nil {
		t.Fatal("expected an error for a reversed slice")
	}
}

func TestSelectShuffleIsDeterministic(t *testing.T) {
	ids := []string{}
	for i := 0; i < 20; i++ {
		ids = append(ids, "inst-"+itoa(i))
	}
	first, _ := Select(mkIDs(ids...), "", "", "", true)
	second, _ := Select(mkIDs(ids...), "", "", "", true)
	for i := 0; i < len(first); i++ {
		if first[i].InstanceID != second[i].InstanceID {
			t.Fatal("shuffle is not deterministic")
		}
	}
	// And it must actually reorder something.
	same := true
	for i := 0; i < len(first); i++ {
		if first[i].InstanceID != ids[i] {
			same = false
		}
	}
	if same {
		t.Fatal("shuffle did not reorder")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}
