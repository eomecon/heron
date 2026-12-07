package bench

import "fmt"
import "os"
import "path/filepath"
import "strconv"
import "strings"
import "sync"
import "time"
import "github.com/eomecon/heron/internal/agent"
import "github.com/eomecon/heron/internal/config"
import "github.com/eomecon/heron/internal/dataset"
import "github.com/eomecon/heron/internal/env"
import "github.com/eomecon/heron/internal/model"

// Runner executes a batch of instances with a bounded worker pool.
type Runner struct {
	Cfg       config.Config
	Store     *Store
	Workers   int
	Progress  func(line string)
	Shutdown  chan struct{}
	mu        sync.Mutex
	completed int
	pending   int
	costs     float64
}

// Options is the CLI-facing bundle of batch knobs.
type Options struct {
	Source       string
	Split        string
	Filter       string
	FilterExpr   string
	Slice        string
	Shuffle      bool
	RedoExisting bool
	Workers      int
	OutputDir    string
	ExitFile     string
}

// Run loads, selects, then processes every instance.
func (r *Runner) Run(opts Options) error {
	instances, err := dataset.Load(opts.Source, opts.Split)
	if err != nil {
		return err
	}
	total := len(instances)

	selected, err := dataset.Select(instances, opts.Filter, opts.FilterExpr, opts.Slice, opts.Shuffle)
	if err != nil {
		return err
	}
	if !opts.RedoExisting {
		before := len(selected)
		selected = FilterDone(selected, r.Store.Done())
		if skipped := before - len(selected); skipped > 0 {
			r.log("skipping " + strconv.Itoa(skipped) + " instances that already have a prediction")
		}
	}
	r.log(fmt.Sprintf("dataset %s: %d loaded, %d selected", opts.Source, total, len(selected)))
	if len(selected) == 0 {
		return nil
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = 1
	}
	if workers > len(selected) {
		workers = len(selected)
	}

	r.mu.Lock()
	r.pending = len(selected)
	r.mu.Unlock()

	jobs := make(chan dataset.Instance)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for inst := range jobs {
				select {
				case <-r.Shutdown:
					return
				default:
				}
				r.processOne(inst)
			}
		}()
	}
	stop := false
	for _, inst := range selected {
		if stop {
			break
		}
		select {
		case <-r.Shutdown:
			stop = true
		case jobs <- inst:
		}
	}
	close(jobs)
	wg.Wait()

	name := opts.ExitFile
	if name == "" {
		name = "exit_statuses.json"
	}
	if err := r.Store.WriteReport(name); err != nil {
		return err
	}
	report := r.Store.Report()
	if report != "" {
		fmt.Fprint(os.Stderr, "\n"+report)
	}
	fmt.Fprintf(os.Stderr, "total cost: $%.4f\n", r.totalCost())
	return nil
}

// processOne runs a single instance and records its prediction no matter how
// it ends: a crash must still leave a preds row, as upstream does.
func (r *Runner) processOne(inst dataset.Instance) {
	id := inst.InstanceID
	status := ""
	submission := ""
	extra := map[string]any{}

	if err := r.Store.Prepare(id); err != nil {
		r.log("[" + id + "] prepare failed: " + err.Error())
	}

	var envImpl agent.Environment
	var docker *env.Docker
	defer func() {
		if docker != nil {
			docker.Close()
		}
	}()

	cfg := r.Cfg
	// Each instance gets its own trajectory path inside its own directory.
	cfg.Agent.OutputPath = filepath.Join(r.Store.InstanceDir(id), id+".traj.json")

	func() {
		defer func() {
			// Recover per instance: one broken task must not kill the batch.
			if rec := recover(); rec != nil {
				status = "Panic"
				submission = ""
				extra["panic"] = fmt.Sprint(rec)
			}
		}()

		if r.Cfg.Environment.Class == "docker" {
			image := inst.ImageNameFor()
			r.log("[" + id + "] starting container " + image)
			d, err := env.NewDocker(env.Docker{
				Image:       image,
				Cwd:         r.Cfg.Environment.Cwd,
				Env:         r.Cfg.Environment.Env,
				ForwardEnv:  r.Cfg.Environment.ForwardEnv,
				Timeout:     time.Duration(r.Cfg.Environment.Timeout) * time.Second,
				Interpreter: r.Cfg.Environment.Interpreter,
				PullTimeout: time.Duration(r.Cfg.Environment.PullTimeout) * time.Second,
			})
			if err != nil {
				status = "DockerError"
				extra["exception_str"] = err.Error()
				return
			}
			docker = d
			envImpl = d
		} else {
			envImpl = env.NewLocal(r.Cfg.Environment.Cwd, r.Cfg.Environment.Env, time.Duration(r.Cfg.Environment.Timeout)*time.Second)
		}

		a := agent.New(agent.Settings{
			SystemTemplate:       cfg.Agent.SystemTemplate,
			InstanceTemplate:     cfg.Agent.InstanceTemplate,
			FormatErrorTemplate:  cfg.Agent.FormatErrorTemplate,
			StepLimit:            cfg.Agent.StepLimit,
			CostLimit:            cfg.Agent.CostLimit,
			WallTimeLimit:        cfg.Agent.WallTimeLimit,
			MaxConsecutiveFmtErr: cfg.Agent.MaxConsecutiveFmtErr,
			OutputPath:           cfg.Agent.OutputPath,
			Mode:                 "yolo",
			WhitelistActions:     cfg.Agent.WhitelistActions,
			ActionProtocol:       cfg.Agent.ActionProtocol,
			ActionPattern:        cfg.Agent.ActionPattern,
		}, buildModel(cfg), envImpl)
		a.Parser = buildParser(cfg)

		exit := a.Task(inst.ProblemStatement, inst.Vars())
		status = strOf(exit["exit_status"])
		submission = strOf(exit["submission"])
		if a.SaveError != "" {
			r.log("[" + id + "] trajectory was not written: " + a.SaveError)
		}
		r.addCost(a.Cost)
	}()

	// The prediction is the patch the agent printed, per the SWE-bench prompt.
	if err := r.Store.SavePred(Pred{
		ModelNameOrPath: r.Cfg.Model.Name,
		InstanceID:      id,
		ModelPatch:      submission,
	}); err != nil {
		r.log("[" + id + "] saving prediction failed: " + err.Error())
	}

	counts := r.Store.RecordStatus(id, status)
	r.mu.Lock()
	r.completed++
	done := r.completed
	r.mu.Unlock()
	r.log(fmt.Sprintf("[%d/%d] %s -> %s  %s", done, r.total(), id, orNone(status), summarize(counts)))
}

func (r *Runner) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending
}

func (r *Runner) addCost(c float64) {
	r.mu.Lock()
	r.costs += c
	r.mu.Unlock()
}

func (r *Runner) totalCost() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.costs
}

func (r *Runner) log(line string) {
	if r.Progress != nil {
		r.Progress(line)
	}
}

func summarize(counts map[string]int) string {
	parts := make([]string, 0, len(counts))
	for k, v := range counts {
		parts = append(parts, k+"="+strconv.Itoa(v))
	}
	return strings.Join(parts, " ")
}

func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// buildModel picks the transport, same rule as the CLI.
func buildModel(cfg config.Config) agent.Model {
	transport := cfg.Model.Transport
	if transport == "" {
		transport = "chat"
		if cfg.Agent.ActionProtocol == "responses" {
			transport = "responses"
		}
	}
	if transport == "responses" {
		return model.NewResponses(cfg.Model, os.Getenv)
	}
	return model.NewChat(cfg.Model, os.Getenv)
}

// buildParser picks the action protocol.
func buildParser(cfg config.Config) agent.ActionParser {
	switch cfg.Agent.ActionProtocol {
	case "text":
		p, err := agent.NewTextParser(cfg.Agent.ActionPattern)
		if err != nil {
			return agent.ToolcallParser{}
		}
		return p
	case "responses":
		return agent.ResponsesParser{}
	}
	return agent.ToolcallParser{}
}
