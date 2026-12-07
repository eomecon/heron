package main

import "bufio"
import "flag"
import "fmt"
import "os"
import "path/filepath"
import "strings"
import "time"

import "github.com/eomecon/heron/internal/agent"
import "github.com/eomecon/heron/internal/config"
import "github.com/eomecon/heron/internal/env"
import "github.com/eomecon/heron/internal/model"
import "github.com/eomecon/heron/internal/msg"
import "github.com/eomecon/heron/internal/prompt"

// These are inherited from the framework at build time by design; see
// docs/xgo-notes.md for why the entry point is a plain .xgo file rather
// than a cobra Classfile.

var (
	configPaths stringList
	overrides   stringList
	task        string
	mode        string
	protocol    string
	pattern     string
	printOnly   bool
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	// A "bench" first argument switches to the batch runner, which has its own
	// flag set. Keeping it a subcommand avoids two flag registries colliding.
	if len(os.Args) > 1 && os.Args[1] == "bench" {
		os.Exit(benchMain(os.Args[2:]))
	}

	flag.Var(&configPaths, "c", "config file (repeatable, later wins)")
	flag.Var(&overrides, "o", "override key=value (repeatable)")
	flag.StringVar(&task, "t", "", "task for the agent (default: first positional arg)")
	flag.StringVar(&mode, "mode", "", "human | confirm | yolo")
	flag.StringVar(&protocol, "protocol", "", "action protocol: toolcall | text | responses")
	flag.StringVar(&pattern, "pattern", "", "text protocol regex (default: fenced mswea_bash_command)")
	flag.BoolVar(&printOnly, "print-config", false, "print the merged config and exit")
	flag.Usage = usage
	flag.Parse()

	paths := []string(configPaths)
	if len(paths) == 0 {
		paths = []string{"config/mini.yaml"}
	}
	cfg, err := config.Load(paths, overrides)
	if err != nil {
		fmt.Fprintln(os.Stderr, "heron:", err)
		os.Exit(2)
	}
	if mode != "" {
		cfg.Agent.Mode = mode
	}
	if protocol != "" {
		cfg.Agent.ActionProtocol = protocol
	}
	if pattern != "" {
		cfg.Agent.ActionPattern = pattern
	}
	if t := taskOrDefault(task, flag.Args()); t != "" {
		cfg.Task = t
	}
	if cfg.Task == "" {
		fmt.Fprintln(os.Stderr, "heron: no task given (pass it as the first argument or -t)")
		usage()
		os.Exit(2)
	}
	fillDefaults(&cfg)

	// Printing the config runs nothing, so it must work without a terminal.
	if printOnly {
		printConfig(cfg)
		return
	}
	// confirm mode means "ask before running anything". With no terminal there
	// is nobody to ask, so refuse rather than silently executing commands.
	if (cfg.Agent.Mode == "confirm" || cfg.Agent.Mode == "human") && !hasTTY() {
		fmt.Fprintf(os.Stderr, "heron: mode=%s needs a terminal; use -mode yolo for unattended runs\n", cfg.Agent.Mode)
		os.Exit(2)
	}
	run(cfg)
}

// benchMain parses its own flags, loads the config, then runs the batch.
func benchMain(args []string) int {
	name := filepath.Base(os.Args[0])
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		benchHelp(name)
		return 0
	}
	bf, err := parseBenchFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "heron bench:", err)
		benchHelp(name)
		return 2
	}

	// Batch configs are the same YAML as single runs; the task template comes
	// from the file, and per-instance fields are substituted at render time.
	paths := bf.configPaths
	if len(paths) == 0 {
		paths = []string{"config/swebench.yaml"}
	}
	cfg, err := config.Load(paths, bf.overrides)
	if err != nil {
		fmt.Fprintln(os.Stderr, "heron bench:", err)
		return 2
	}
	fillDefaults(&cfg)
	return runBench(cfg, bf)
}

func taskOrDefault(flagTask string, args []string) string {
	if flagTask != "" {
		return flagTask
	}
	return strings.Join(args, " ")
}

func fillDefaults(cfg *config.Config) {
	if cfg.Agent.SystemTemplate == "" {
		cfg.Agent.SystemTemplate = prompt.DefaultSystem
	}
	if cfg.Agent.InstanceTemplate == "" {
		cfg.Agent.InstanceTemplate = prompt.DefaultInstance
	}
	if cfg.Agent.FormatErrorTemplate == "" {
		cfg.Agent.FormatErrorTemplate = prompt.FormatErrorTemplate
	}
	if cfg.Agent.MaxConsecutiveFmtErr == 0 {
		cfg.Agent.MaxConsecutiveFmtErr = 3
	}
	if cfg.Agent.Mode == "" {
		cfg.Agent.Mode = "confirm"
	}
	if cfg.Agent.ActionProtocol == "" {
		cfg.Agent.ActionProtocol = "toolcall"
	}
	if cfg.Environment.Timeout == 0 {
		cfg.Environment.Timeout = 30
	}
}

func buildAgent(cfg config.Config) *agent.Agent {
	mdl := newModel(cfg)
	environment := env.NewLocal(cfg.Environment.Cwd, cfg.Environment.Env, time.Duration(cfg.Environment.Timeout)*time.Second)
	a := agent.New(agent.Settings{
		SystemTemplate:       cfg.Agent.SystemTemplate,
		InstanceTemplate:     cfg.Agent.InstanceTemplate,
		FormatErrorTemplate:  cfg.Agent.FormatErrorTemplate,
		StepLimit:            cfg.Agent.StepLimit,
		CostLimit:            cfg.Agent.CostLimit,
		WallTimeLimit:        cfg.Agent.WallTimeLimit,
		MaxConsecutiveFmtErr: cfg.Agent.MaxConsecutiveFmtErr,
		OutputPath:           cfg.Agent.OutputPath,
		Mode:                 cfg.Agent.Mode,
		WhitelistActions:     cfg.Agent.WhitelistActions,
		ConfirmExit:          cfg.Agent.ConfirmExit,
		ActionProtocol:       cfg.Agent.ActionProtocol,
		ActionPattern:        cfg.Agent.ActionPattern,
	}, mdl, environment)

	a.Parser = newParser(cfg)

	a.OnMessage = printMessage
	if cfg.Agent.Mode == "confirm" {
		a.Confirm = askConfirmation
	}
	if cfg.Agent.Mode == "human" {
		a.HumanPrompt = askCommand
	}
	if cfg.Agent.ConfirmExit && ttyReader != nil {
		a.OnExitAsk = askNewTask
	}
	return a
}

// newModel picks the transport. The action protocol decides it by default:
// "responses" needs the Responses API client, everything else is chat-shaped.
func newModel(cfg config.Config) agent.Model {
	// transport wins when set; otherwise the action protocol implies it, since
	// function_call items only exist on the Responses API.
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

// newParser builds the action protocol, exiting on a bad regex.
func newParser(cfg config.Config) agent.ActionParser {
	switch cfg.Agent.ActionProtocol {
	case "text":
		parser, err := agent.NewTextParser(cfg.Agent.ActionPattern)
		if err != nil {
			fmt.Fprintln(os.Stderr, "heron: bad action pattern:", err)
			os.Exit(2)
		}
		return parser
	case "responses":
		return agent.ResponsesParser{}
	}
	return agent.ToolcallParser{}
}

// askCommand prompts for a command in human mode. An empty line quits.
func askCommand() (string, bool) {
	fmt.Fprint(os.Stderr, "\033[33m[heron] command (empty to quit):\033[0m ")
	line, err := ttyReadLine()
	if err != nil {
		return "", false
	}
	cmd := strings.TrimSpace(line)
	if cmd == "" {
		return "", false
	}
	return cmd, true
}

func run(cfg config.Config) {
	a := buildAgent(cfg)
	exit := a.Task(cfg.Task, nil)

	status := toStr(exit["exit_status"])
	submission := toStr(exit["submission"])
	fmt.Fprintf(os.Stderr, "\n[heron] status=%s calls=%d cost=$%.4f\n", status, a.NCalls, a.Cost)
	if submission != "" {
		fmt.Println(submission)
	}
	if cfg.Agent.OutputPath != "" {
		if a.SaveError != "" {
			fmt.Fprintf(os.Stderr, "[heron] trajectory was not written: %s\n", a.SaveError)
		} else {
			fmt.Fprintf(os.Stderr, "[heron] trajectory: %s\n", cfg.Agent.OutputPath)
		}
	}
	if status != "Submitted" {
		os.Exit(1)
	}
}

func toStr(v any) string {
	s, _ := v.(string)
	return s
}

func printMessage(m msg.Message) {
	switch m.Role() {
	case "assistant":
		fmt.Fprintf(os.Stderr, "\n\033[31m[heron]\033[0m step %s\n", colorCost(m))
		if text := m.ContentString(); text != "" {
			fmt.Fprintf(os.Stderr, "%s\n", text)
		}
		for _, act := range actionsOf(m) {
			fmt.Fprintf(os.Stderr, "\033[36m$ %s\033[0m\n", act)
		}
	case "tool", "user":
		// Command output. Tool turns carry tool_call_id; a human-issued command
		// only carries raw_output, and both should be echoed.
		if raw, ok := m.Extra()["raw_output"].(string); ok {
			fmt.Fprint(os.Stderr, raw)
			if !strings.HasSuffix(raw, "\n") {
				fmt.Fprintln(os.Stderr)
			}
		}
	}
}

func actionsOf(m msg.Message) []string {
	out := make([]string, 0, 4)
	raw, ok := m.Extra()["actions"].([]map[string]any)
	if !ok {
		return out
	}
	for _, a := range raw {
		c, _ := a["command"].(string)
		out = append(out, c)
	}
	return out
}

func colorCost(m msg.Message) string {
	return "$" + fmt.Sprintf("%.4f", m.ExtraFloat("cost"))
}

const maxShownOutput = 2000

func askConfirmation(commands []string) (bool, string) {
	fmt.Fprintf(os.Stderr, "\n\033[33m[heron] run %d command(s)?\033[0m\n", len(commands))
	for _, c := range commands {
		shown := c
		if len(shown) > maxShownOutput {
			shown = shown[:maxShownOutput] + "..."
		}
		fmt.Fprintf(os.Stderr, "  %s\n", shown)
	}
	fmt.Fprint(os.Stderr, "[enter] confirm, or type a comment to reject: ")
	line, err := ttyReadLine()
	if err != nil {
		return false, "terminal closed"
	}
	note := strings.TrimSpace(line)
	if note == "" {
		return true, ""
	}
	return false, note
}

// askNewTask offers the human a chance to keep going after a submission.
// Returning quit=false continues the loop with the text as a new user turn.
func askNewTask(submission string) (string, bool) {
	fmt.Fprintf(os.Stderr, "\n\033[33m[heron] agent wants to finish.\033[0m Submission:\n%s\n", submission)
	fmt.Fprint(os.Stderr, "type a new task, or [enter] to quit: ")
	line, err := ttyReadLine()
	if err != nil {
		return "", true
	}
	next := strings.TrimSpace(line)
	if next == "" {
		return "", true
	}
	return next, false
}

// ttyReadLine reads one line from the controlling terminal.
// Prompts go to /dev/tty rather than stdin so that `< /dev/null` or a pipe
// cannot be mistaken for a human confirming a command.
func ttyReadLine() (string, error) {
	if ttyReader == nil {
		return "", os.ErrNotExist
	}
	return ttyReader.ReadString('\n')
}

// hasTTY reports whether a controlling terminal is available for prompts.
func hasTTY() bool {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	ttyReader = bufio.NewReader(f)
	return true
}

var ttyReader *bufio.Reader

func usage() {
	name := filepath.Base(os.Args[0])
	fmt.Fprintf(os.Stderr, `%s - mini-swe-agent v2 semantics, one bash tool, one loop

usage:
  %s [flags] "task"
  %s -c config/mini.yaml -o model.temperature=0.2 "task"

flags:
`, name, name, name)
	flag.PrintDefaults()
}

func printConfig(cfg config.Config) {
	fmt.Printf("task: %s\n", cfg.Task)
	fmt.Printf("agent.step_limit: %d\n", cfg.Agent.StepLimit)
	fmt.Printf("agent.cost_limit: %.2f\n", cfg.Agent.CostLimit)
	fmt.Printf("agent.mode: %s\n", cfg.Agent.Mode)
	fmt.Printf("agent.output_path: %s\n", cfg.Agent.OutputPath)
	fmt.Printf("agent.action_protocol: %s\n", cfg.Agent.ActionProtocol)
	fmt.Printf("model.transport: %s\n", cfg.Model.Transport)
	fmt.Printf("model.name: %s\n", cfg.Model.Name)
	fmt.Printf("model.base_url: %s\n", cfg.Model.BaseURL)
	fmt.Printf("model.api_key_env: %s\n", cfg.Model.APIKeyEnv)
	fmt.Printf("model.temperature: %v\n", cfg.Model.Temperature)
	fmt.Printf("environment.timeout: %d\n", cfg.Environment.Timeout)
}
