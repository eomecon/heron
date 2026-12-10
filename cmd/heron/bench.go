package main

import "flag"
import "fmt"
import "os"
import "github.com/eomecon/heron/internal/bench"
import "github.com/eomecon/heron/internal/config"

// benchFlags holds the batch-only knobs. They are parsed separately so the
// single-task path keeps a small, stable flag set.
type benchFlags struct {
	configPaths  []string
	overrides    []string
	subset       string
	split        string
	filter       string
	filterExpr   string
	slice        string
	shuffle      bool
	redoExisting bool
	workers      int
	outputDir    string
	exitFile     string
	envClass     string
}

// parseBenchFlags reads the batch flags from the same argument list.
func parseBenchFlags(args []string) (benchFlags, error) {
	var f benchFlags
	var cfgs, ovs stringList
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	fs.Var(&cfgs, "c", "config file (repeatable, later wins)")
	fs.Var(&ovs, "o", "override key=value (repeatable)")
	fs.StringVar(&f.subset, "subset", "lite", "SWE-bench subset name or a path to a JSONL/JSON file")
	fs.StringVar(&f.split, "split", "dev", "dataset split")
	fs.StringVar(&f.filter, "filter", "", "regex on instance_id")
	fs.StringVar(&f.filterExpr, "filter-expr", "", "expr-lang expression for filtering (e.g. 'repo contains \"django\"')")
	fs.StringVar(&f.slice, "slice", "", "slice of instances, e.g. 0:5")
	fs.BoolVar(&f.shuffle, "shuffle", false, "shuffle before slicing (seeded)")
	fs.BoolVar(&f.redoExisting, "redo-existing", false, "rerun instances that already have a prediction")
	fs.IntVar(&f.workers, "w", 1, "parallel workers")
	fs.StringVar(&f.outputDir, "out", "bench-out", "output directory")
	fs.StringVar(&f.exitFile, "exit-file", "exit_statuses.json", "exit status report filename")
	fs.StringVar(&f.envClass, "env", "", "environment: local | docker (default: from config)")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	f.configPaths = []string(cfgs)
	f.overrides = []string(ovs)
	return f, nil
}

// runBench executes a batch run and returns the process exit code.
func runBench(cfg config.Config, f benchFlags) int {
	if f.envClass != "" {
		cfg.Environment.Class = f.envClass
	}
	if cfg.Environment.Class == "" {
		cfg.Environment.Class = "local"
	}
	if f.workers < 1 {
		f.workers = 1
	}

	store, err := bench.NewStore(f.outputDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "heron bench:", err)
		return 2
	}
	runner := &bench.Runner{
		Cfg:      cfg,
		Store:    store,
		Workers:  f.workers,
		Shutdown: make(chan struct{}),
		Progress: func(line string) {
			fmt.Fprintln(os.Stderr, line)
		},
	}
	err = runner.Run(bench.Options{
		Source:       f.subset,
		Split:        f.split,
		Filter:       f.filter,
		FilterExpr:   f.filterExpr,
		Slice:        f.slice,
		Shuffle:      f.shuffle,
		RedoExisting: f.redoExisting,
		Workers:      f.workers,
		OutputDir:    f.outputDir,
		ExitFile:     f.exitFile,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "heron bench:", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "\npredictions: %s\n", f.outputDir+"/preds.json")
	return 0
}

// benchHelp documents the batch flags without pulling in a help library.
func benchHelp(name string) {
	fmt.Fprintf(os.Stderr, `%[1]s bench - run a SWE-bench subset

usage:
  %[1]s bench [flags] <task-config>
  %[1]s bench -subset lite -slice 0:5 -w 2 -env docker "fix the issue"

flags:
  -c value         config file (repeatable, later wins)
  -o value         override key=value (repeatable)
  -subset string   SWE-bench subset name or a JSONL/JSON path (default lite)
  -split string    dataset split (default dev)
  -filter string   regex on instance_id
  -filter-expr string   expr-lang expression over instance fields
                       (e.g. 'repo contains "django"')
  -slice string    slice of instances, e.g. 0:5
  -shuffle         shuffle before slicing (seeded)
  -redo-existing   rerun instances that already have a prediction
  -w int           parallel workers (default 1)
  -out string      output directory (default bench-out)
  -exit-file string   exit status report filename
  -env string      environment: local | docker

The task template comes from the config file, not the argument list; any
positional argument is ignored so `+"`heron bench -slice 0:5`"+` works alone.

predictions land in <out>/preds.json in the format SWE-bench's harness reads.
`, name)
}
