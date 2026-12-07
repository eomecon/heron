package config

import "errors"
import "os"
import "strconv"
import "strings"

import yaml "github.com/goccy/go-yaml"
import "github.com/eomecon/heron/internal/model"

// Agent is the loop budget and behavior knobs.
type Agent struct {
	SystemTemplate         string  `yaml:"system_template"`
	InstanceTemplate       string  `yaml:"instance_template"`
	StepLimit              int     `yaml:"step_limit"`
	CostLimit              float64 `yaml:"cost_limit"`
	WallTimeLimit          int     `yaml:"wall_time_limit_seconds"`
	MaxConsecutiveFmtErr   int     `yaml:"max_consecutive_format_errors"`
	FormatErrorTemplate    string  `yaml:"format_error_template"`
	OutputPath             string  `yaml:"output_path"`
	Mode                   string  `yaml:"mode"`
	WhitelistActions       []string `yaml:"whitelist_actions"`
	ConfirmExit            bool     `yaml:"confirm_exit"`
	ActionProtocol         string   `yaml:"action_protocol"`
	ActionPattern          string   `yaml:"action_pattern"`
}

// Environment is the YAML-facing transport for the sandbox.
type Environment struct {
	Class        string            `yaml:"environment_class"`
	Cwd          string            `yaml:"cwd"`
	Env          map[string]string `yaml:"env"`
	ForwardEnv   []string          `yaml:"forward_env"`
	Timeout      int               `yaml:"timeout"`
	Interpreter  []string          `yaml:"interpreter"`
	PullTimeout  int               `yaml:"pull_timeout"`
	ContainerTTL string            `yaml:"container_timeout"`
}

// Config is the whole layered file: agent + model + environment.
// Task and the format-error template ride along so -print-config can show them.
type Config struct {
	Task                string       `yaml:"task"`
	Agent               Agent        `yaml:"agent"`
	Model               model.Config `yaml:"model"`
	Environment         Environment  `yaml:"environment"`
}

// Defaults returns the values used when a file omits them.
func Defaults() Config {
	return Config{
		Agent: Agent{
			StepLimit:            0,
			CostLimit:            3.0,
			WallTimeLimit:        0,
			MaxConsecutiveFmtErr: 3,
			Mode:                 "confirm",
			ConfirmExit:          true,
		},
		Model: model.Config{
			BaseURL:     "https://api.openai.com/v1",
			APIKeyEnv:   "OPENAI_API_KEY",
			Temperature: 0.0,
			MaxTokens:   0,
			TimeoutSecs: 180,
			MaxRetries:  2,
		},
		Environment: Environment{
			Class:       "local",
			Timeout:     30,
			PullTimeout: 300,
		},
	}
}

// Load merges the given YAML files in order, then applies key=value overrides.
// Later files win; overrides beat every file. Dotted keys reach nested fields.
func Load(paths []string, overrides []string) (Config, error) {
	cfg := Defaults()
	for _, p := range paths {
		raw, e := os.ReadFile(p)
		if e != nil {
			return cfg, errors.New("reading config " + p + ": " + e.Error())
		}
		if e := yaml.UnmarshalWithOptions(raw, &cfg, yaml.Strict()); e != nil {
			return cfg, errors.New("parsing config " + p + ": " + e.Error())
		}
	}
	for _, ov := range overrides {
		if e := applyOverride(&cfg, ov); e != nil {
			return cfg, e
		}
	}
	return cfg, nil
}

// applyOverride handles one dotted key=value pair, e.g. model.temperature=0.5.
func applyOverride(cfg *Config, ov string) error {
	key, val, ok := strings.Cut(ov, "=")
	if !ok {
		return errors.New("override must be key=value: " + ov)
	}
	key = strings.TrimSpace(key)
	val = strings.TrimSpace(val)
	switch key {
	case "agent.step_limit":
		n, e := strconv.Atoi(val)
		if e != nil {
			return errors.New("bad int for " + key + ": " + val)
		}
		cfg.Agent.StepLimit = n
	case "agent.cost_limit":
		f, e := strconv.ParseFloat(val, 64)
		if e != nil {
			return errors.New("bad float for " + key + ": " + val)
		}
		cfg.Agent.CostLimit = f
	case "agent.wall_time_limit_seconds":
		n, e := strconv.Atoi(val)
		if e != nil {
			return errors.New("bad int for " + key + ": " + val)
		}
		cfg.Agent.WallTimeLimit = n
	case "agent.mode":
		cfg.Agent.Mode = val
	case "agent.action_protocol":
		cfg.Agent.ActionProtocol = val
	case "model.transport":
		cfg.Model.Transport = val
	case "agent.action_pattern":
		cfg.Agent.ActionPattern = val
	case "agent.output_path":
		cfg.Agent.OutputPath = val
	case "agent.confirm_exit":
		cfg.Agent.ConfirmExit = val == "true"
	case "model.name":
		cfg.Model.Name = val
	case "model.base_url":
		cfg.Model.BaseURL = val
	case "model.api_key_env":
		cfg.Model.APIKeyEnv = val
	case "model.api_key":
		cfg.Model.APIKey = val
	case "model.temperature":
		f, e := strconv.ParseFloat(val, 64)
		if e != nil {
			return errors.New("bad float for " + key + ": " + val)
		}
		cfg.Model.Temperature = f
	case "model.max_tokens":
		n, e := strconv.Atoi(val)
		if e != nil {
			return errors.New("bad int for " + key + ": " + val)
		}
		cfg.Model.MaxTokens = n
	case "model.price_input":
		f, e := strconv.ParseFloat(val, 64)
		if e != nil {
			return errors.New("bad float for " + key + ": " + val)
		}
		cfg.Model.PriceInput = f
	case "model.price_output":
		f, e := strconv.ParseFloat(val, 64)
		if e != nil {
			return errors.New("bad float for " + key + ": " + val)
		}
		cfg.Model.PriceOutput = f
	case "environment.timeout":
		n, e := strconv.Atoi(val)
		if e != nil {
			return errors.New("bad int for " + key + ": " + val)
		}
		cfg.Environment.Timeout = n
	case "environment.cwd":
		cfg.Environment.Cwd = val
	case "environment.environment_class":
		cfg.Environment.Class = val
	case "environment.interpreter":
		// Comma-separated, e.g. "bash -c" or "sh -c".
		parts := strings.Fields(strings.ReplaceAll(val, ",", " "))
		if len(parts) == 0 {
			return errors.New("empty interpreter for " + key)
		}
		cfg.Environment.Interpreter = parts
	case "environment.container_timeout":
		cfg.Environment.ContainerTTL = val
	case "environment.pull_timeout":
		n, e := strconv.Atoi(val)
		if e != nil {
			return errors.New("bad int for " + key + ": " + val)
		}
		cfg.Environment.PullTimeout = n
	default:
		return errors.New("unknown override key: " + key)
	}
	return nil
}