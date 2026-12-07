package dataset

import "bufio"
import "github.com/eomecon/heron/internal/jsonx"
import "errors"
import "fmt"
import "io"
import "net/http"
import "net/url"
import "os"
import "regexp"
import "sort"
import "strconv"
import "strings"
import "time"

import "github.com/expr-lang/expr"

// Instance is one benchmark task, keeping the SWE-bench field names so a
// downloaded row and a local JSONL line parse into the same struct.
type Instance struct {
	InstanceID       string `json:"instance_id"`
	Repo             string `json:"repo"`
	BaseCommit       string `json:"base_commit"`
	ProblemStatement string `json:"problem_statement"`
	Patch            string `json:"patch"`
	TestPatch        string `json:"test_patch"`
	Version          string `json:"version"`
	EnvironmentSetup string `json:"environment_setup_commit"`
	FailToPass       string `json:"FAIL_TO_PASS"`
	PassToPass       string `json:"PASS_TO_PASS"`
	HintsText        string `json:"hints_text"`
	CreatedAt        string `json:"created_at"`
	ImageName        string `json:"image_name"`
	DockerImage      string `json:"docker_image"`
}

// Subsets maps the short names upstream accepts onto dataset paths.
// A value that is not in this map is treated as a path or dataset id.
var Subsets = map[string]string{
	"full":         "princeton-nlp/SWE-Bench",
	"verified":     "princeton-nlp/SWE-Bench_Verified",
	"lite":         "princeton-nlp/SWE-bench_Lite",
	"multimodal":   "princeton-nlp/SWE-Bench_Multimodal",
	"multilingual": "swe-bench/SWE-Bench_Multilingual",
	"smith":        "SWE-bench/SWE-smith",
	"rebench":      "nebius/SWE-rebench",
}

// ImageName is the docker image a SWE-bench instance runs in.
// The dataset has no image field, so it is derived from the instance id the
// same way upstream does, including the double-underscore workaround.
func (i Instance) ImageNameFor() string {
	if i.ImageName != "" {
		return i.ImageName
	}
	if i.DockerImage != "" {
		return i.DockerImage
	}
	safe := strings.ReplaceAll(i.InstanceID, "__", "_1776_")
	return "docker.io/swebench/sweb.eval.x86_64." + safe + ":latest"
}

// Vars exposes the instance fields to prompt templates, so a config can use
// {{instance_id}}, {{repo}}, {{problem_statement}} and so on. It is also the
// environment for --filter-expr, so it carries every dataset field.
func (i Instance) Vars() map[string]any {
	return map[string]any{
		"instance_id":              i.InstanceID,
		"repo":                     i.Repo,
		"base_commit":              i.BaseCommit,
		"problem_statement":        i.ProblemStatement,
		"patch":                    i.Patch,
		"test_patch":               i.TestPatch,
		"version":                  i.Version,
		"environment_setup_commit": i.EnvironmentSetup,
		"FAIL_TO_PASS":             i.FailToPass,
		"PASS_TO_PASS":             i.PassToPass,
		"hints_text":               i.HintsText,
		"created_at":               i.CreatedAt,
		"image_name":               i.ImageName,
		"docker_image":             i.DockerImage,
		// Lowercase aliases kept for templates written before the dataset
		// field names were adopted.
		"environment_setup": i.EnvironmentSetup,
		"fail_to_pass":      i.FailToPass,
		"pass_to_pass":      i.PassToPass,
	}
}

// Load reads instances from a local JSONL/JSON file or from the HF dataset
// server. A path that exists on disk wins, so runs are reproducible offline.
func Load(source, split string) ([]Instance, error) {
	if source == "" {
		return nil, errors.New("no dataset given")
	}
	if _, err := os.Stat(source); err == nil {
		return loadFile(source)
	}
	id, ok := Subsets[source]
	if !ok {
		id = source
	}
	return loadHF(id, split)
}

func loadFile(path string) ([]Instance, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("opening dataset " + path + ": " + err.Error())
	}
	//nolint:errcheck // a read-only file's Close cannot lose data
	defer f.Close()

	// A JSON array is accepted too, so a downloaded file needs no conversion.
	if strings.HasSuffix(path, ".json") && !strings.HasSuffix(path, ".jsonl") {
		raw, err := io.ReadAll(f)
		if err != nil {
			return nil, errors.New("reading " + path + ": " + err.Error())
		}
		var list []Instance
		if e := jsonx.Unmarshal(raw, &list); e != nil {
			return nil, errors.New("parsing " + path + ": " + e.Error())
		}
		return list, nil
	}

	out := []Instance{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var inst Instance
		if e := jsonx.Unmarshal([]byte(line), &inst); e != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, e)
		}
		if inst.InstanceID == "" {
			return nil, fmt.Errorf("%s:%d: missing instance_id", path, lineNo)
		}
		out = append(out, inst)
	}
	if e := scanner.Err(); e != nil {
		return nil, errors.New("reading " + path + ": " + e.Error())
	}
	return out, nil
}

// hfPage is the slice of the datasets-server rows response we consume.
type hfPage struct {
	Rows []struct {
		Row Instance `json:"row"`
	} `json:"rows"`
	NumRowsTotal int `json:"num_rows_total"`
}

// loadHF pages through the Hugging Face datasets server. No Python, no
// `datasets` package: one HTTP call per page.
func loadHF(datasetID, split string) ([]Instance, error) {
	if split == "" {
		split = "dev"
	}
	client := &http.Client{Timeout: 60 * time.Second}
	const pageSize = 100

	out := []Instance{}
	offset := 0
	for {
		endpoint := "https://datasets-server.huggingface.co/rows?" +
			"dataset=" + url.QueryEscape(datasetID) +
			"&config=default&split=" + url.QueryEscape(split) +
			"&offset=" + strconv.Itoa(offset) +
			"&length=" + strconv.Itoa(pageSize)

		resp, err := client.Get(endpoint)
		if err != nil {
			return nil, errors.New("fetching dataset: " + err.Error())
		}
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, errors.New("reading dataset response: " + readErr.Error())
		}
		if resp.StatusCode != 200 {
			return nil, errors.New("fetching dataset: http " + strconv.Itoa(resp.StatusCode) + ": " + snippet(string(raw)))
		}

		var page hfPage
		if e := jsonx.Unmarshal(raw, &page); e != nil {
			return nil, errors.New("parsing dataset page: " + e.Error())
		}
		if len(page.Rows) == 0 {
			break
		}
		for _, r := range page.Rows {
			out = append(out, r.Row)
		}
		offset += len(page.Rows)
		if page.NumRowsTotal > 0 && offset >= page.NumRowsTotal {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("dataset " + datasetID + " split " + split + " returned no rows")
	}
	return out, nil
}

func snippet(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

// Select applies filter / slice / shuffle in the same order as upstream:
// shuffle first (seeded, so runs are comparable), then filter, then slice.
// filterExpr is an expr-lang expression that can reference instance fields.
func Select(instances []Instance, filterSpec string, filterExpr string, sliceSpec string, shuffle bool) ([]Instance, error) {
	out := make([]Instance, len(instances))
	copy(out, instances)

	if shuffle {
		// Sort by id first so the result does not depend on download order.
		sort.Slice(out, func(i, j int) bool { return out[i].InstanceID < out[j].InstanceID })
		seed := uint64(42)
		for i := len(out) - 1; i > 0; i-- {
			seed = seed*6364136223846793005 + 1442695040888963407
			j := int(seed >> 33 % uint64(i+1))
			out[i], out[j] = out[j], out[i]
		}
	}

	// Apply expr filter first (more flexible than regex)
	if filterExpr != "" {
		// The environment is dynamic: instances carry whatever fields the
		// dataset has, keyed by their dataset names (repo, instance_id, ...).
		// Undefined keys are allowed so a typo surfaces as "no match" rather
		// than a compile error on an unknown field.
		program, err := expr.Compile(filterExpr, expr.Env(map[string]any{}), expr.AllowUndefinedVariables())
		if err != nil {
			return nil, errors.New("bad --filter-expr: " + err.Error())
		}
		kept := make([]Instance, 0, len(out))
		for _, inst := range out {
			env := inst.Vars()
			result, err := expr.Run(program, env)
			if err != nil {
				return nil, errors.New("expr evaluation failed: " + err.Error())
			}
			if match, ok := result.(bool); ok && match {
				kept = append(kept, inst)
			}
		}
		out = kept
	}

	// Then apply regex filter (backward compatible)
	if filterSpec != "" {
		re, err := regexp.Compile(filterSpec)
		if err != nil {
			return nil, errors.New("bad --filter regex: " + err.Error())
		}
		kept := make([]Instance, 0, len(out))
		for _, inst := range out {
			if re.MatchString(inst.InstanceID) {
				kept = append(kept, inst)
			}
		}
		out = kept
	}

	if sliceSpec != "" {
		began, ended, err := parseSlice(sliceSpec, len(out))
		if err != nil {
			return nil, err
		}
		out = out[began:ended]
	}
	return out, nil
}

// parseSlice understands "start:end", "start:" and ":end", like Python slices.
func parseSlice(spec string, length int) (int, int, error) {
	parts := strings.Split(spec, ":")
	if len(parts) != 2 {
		return 0, 0, errors.New("--slice must look like 0:5 (got " + spec + ")")
	}
	began := 0
	ended := length
	if strings.TrimSpace(parts[0]) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			return 0, 0, errors.New("--slice start is not a number: " + parts[0])
		}
		began = n
	}
	if strings.TrimSpace(parts[1]) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil {
			return 0, 0, errors.New("--slice end is not a number: " + parts[1])
		}
		ended = n
	}
	if began < 0 {
		began = 0
	}
	if ended > length {
		ended = length
	}
	if began > ended {
		return 0, 0, errors.New("--slice start is past the end: " + spec)
	}
	return began, ended, nil
}
