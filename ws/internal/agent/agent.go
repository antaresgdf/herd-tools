// Package agent knows how to start the coding agents ws works with: the
// flags that choose a model and an effort, for an interactive session in a
// task's space and for a one-shot answer such as a commit message.
//
// Agents change their flags between versions; this table is the one place
// that names them.
package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Profile chooses an agent and, when it takes them, its model and effort.
// An empty model or effort leaves the agent's own default.
type Profile struct {
	Agent  string `json:"agent"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// Spec is what ws knows about one agent.
type Spec struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// Program is the agent's command, looked up in the login shell.
	Program string `json:"program"`
	// Efforts and Models are suggestions for people; others pass as given,
	// since agents add levels and models faster than releases come out.
	Efforts []string `json:"efforts"`
	Models  []string `json:"models"`

	flags func(model, effort string) []string
	print func(model, effort, out string) []string // argv after Program; prompt on stdin
	// outFile: the answer is written to the file print names, not stdout.
	outFile bool
	// parse reads the answer from stdout, which may start with what the
	// person's shell startup files print.
	parse func(stdout string) (string, error)
	// help prints the flags; needs are the ones ws passes.
	help  []string
	needs []string
}

var specs = []Spec{
	{
		Key: "claude", Name: "Claude Code", Program: "claude",
		Efforts: []string{"low", "medium", "high", "xhigh", "max"},
		Models:  []string{"fable", "opus", "sonnet", "haiku"},
		flags: func(model, effort string) []string {
			return flagPairs("--model", model, "--effort", effort)
		},
		print: func(model, effort, _ string) []string {
			// The system prompt replaces the person's output style and
			// instructions: they shape chat answers, not this one.
			return append([]string{"-p", "--tools", "", "--no-session-persistence", "--output-format", "json", "--system-prompt", AskSystem},
				flagPairs("--model", model, "--effort", effort)...)
		},
		parse: claudeResult,
		help:  []string{"--help"},
		needs: []string{"--print", "--model", "--effort", "--tools", "--no-session-persistence", "--output-format", "--system-prompt"},
	},
	{
		Key: "codex", Name: "Codex", Program: "codex",
		Efforts: []string{"minimal", "low", "medium", "high", "xhigh"},
		Models:  []string{},
		flags: func(model, effort string) []string {
			return codexFlags(model, effort)
		},
		print: func(model, effort, out string) []string {
			return append(append([]string{"exec", "--ephemeral", "--sandbox", "read-only", "--skip-git-repo-check", "--color", "never", "-o", out},
				codexFlags(model, effort)...), "-")
		},
		outFile: true,
		help:    []string{"exec", "--help"},
		needs:   []string{"--model", "--config", "--ephemeral", "--sandbox", "--skip-git-repo-check", "--color", "--output-last-message"},
	},
}

func codexFlags(model, effort string) []string {
	out := flagPairs("-m", model)
	if effort != "" {
		out = append(out, "-c", `model_reasoning_effort="`+effort+`"`)
	}
	return out
}

// flagPairs returns flag, value for each pair whose value is set.
func flagPairs(pairs ...string) []string {
	var out []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out = append(out, pairs[i], pairs[i+1])
		}
	}
	return out
}

// Specs lists the agents that take a model and an effort.
func Specs() []Spec { return slices.Clone(specs) }

// Lookup returns the spec of key.
func Lookup(key string) (Spec, bool) {
	i := slices.IndexFunc(specs, func(s Spec) bool { return s.Key == key })
	if i < 0 {
		return Spec{}, false
	}
	return specs[i], true
}

var (
	keyPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	modelPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]*$`)
	effortPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// Check reports what is wrong with p. Only agents of the table take a model
// or an effort: ws does not know the flags of the others.
func (p Profile) Check() error {
	if !keyPattern.MatchString(p.Agent) {
		return fmt.Errorf("agent %q: want a key such as claude or codex", p.Agent)
	}
	if p.Model != "" && !modelPattern.MatchString(p.Model) {
		return fmt.Errorf("model %q: want a name such as opus or gpt-5", p.Model)
	}
	if p.Effort != "" && !effortPattern.MatchString(p.Effort) {
		return fmt.Errorf("effort %q: want a level such as low or high", p.Effort)
	}
	if _, ok := Lookup(p.Agent); !ok && (p.Model != "" || p.Effort != "") {
		return fmt.Errorf("agent %q: ws knows no model or effort flags for it; leave them empty", p.Agent)
	}
	return nil
}

// Interactive returns run, the command that starts the agent (as Herdr
// names it), with the flags of p's model and effort.
func Interactive(p Profile, run []string) ([]string, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	if len(run) == 0 {
		return nil, errors.New("no command to start the agent")
	}
	s, ok := Lookup(p.Agent)
	if !ok {
		return slices.Clone(run), nil
	}
	return append(slices.Clone(run), s.flags(p.Model, p.Effort)...), nil
}

// AskSystem is the system prompt of a one-shot answer, where the agent
// takes one.
const AskSystem = "You answer one request from a tool. Follow its instructions exactly and answer with the requested text only."

// ErrNoPrint means ws cannot ask the agent for a one-shot answer.
var ErrNoPrint = errors.New("ws can ask only claude or codex for an answer")

// Ask runs the agent of p once in dir with prompt on its standard input and
// returns its answer. The agent gets no tools and keeps no session. It runs
// in the person's login shell, so it finds its program and its login as in
// a terminal.
func Ask(ctx context.Context, p Profile, dir, prompt string) (string, error) {
	if err := p.Check(); err != nil {
		return "", err
	}
	s, ok := Lookup(p.Agent)
	if !ok {
		return "", fmt.Errorf("%s: %w", p.Agent, ErrNoPrint)
	}
	out := ""
	if s.outFile {
		f, err := os.CreateTemp("", "ws-agent-*.txt")
		if err != nil {
			return "", fmt.Errorf("answer file: %w", err)
		}
		out = f.Name()
		_ = f.Close()
		defer func() { _ = os.Remove(out) }()
	}
	argv := append([]string{s.Program}, s.print(p.Model, p.Effort, out)...)
	cmd := loginShell(ctx, argv)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s gave no answer in time: %w", s.Name, ctx.Err())
		}
		return "", fmt.Errorf("%s failed: %w: %s", s.Name, err, lastLine(stderr.String(), stdout.String()))
	}
	var answer string
	if s.parse != nil {
		a, err := s.parse(stdout.String())
		if err != nil {
			return "", fmt.Errorf("%s: %w", s.Name, err)
		}
		answer = a
	}
	if s.outFile {
		data, err := os.ReadFile(out)
		if err != nil {
			return "", fmt.Errorf("read the answer of %s: %w", s.Name, err)
		}
		answer = string(data)
	}
	return answer, nil
}

// loginShell runs argv through the person's interactive login shell, as
// Herdr starts agents: a GUI app's PATH often lacks the folders agents live
// in, such as ~/.local/bin, and startup files set it.
func loginShell(ctx context.Context, argv []string) *exec.Cmd {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	// The arguments stay as given: the shell parses only the fixed script.
	script := `exec "$0" "$@"`
	if filepath.Base(shell) == "fish" {
		script = "exec $argv"
	}
	return exec.CommandContext(ctx, shell, append([]string{"-ilc", script}, argv...)...)
}

// claudeResult reads the result claude -p --output-format json prints last:
// one object, or in newer versions an array of messages that ends with it.
func claudeResult(stdout string) (string, error) {
	type result struct {
		Type    string `json:"type"`
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		var list []result
		var one result
		switch {
		case strings.HasPrefix(line, "[") && json.Unmarshal([]byte(line), &list) == nil:
		case strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &one) == nil:
			list = []result{one}
		default:
			continue
		}
		for k := len(list) - 1; k >= 0; k-- {
			r := list[k]
			if r.Type != "" && r.Type != "result" {
				continue
			}
			if r.IsError {
				return "", errors.New(cmp.Or(r.Result, "the agent reported an error"))
			}
			return r.Result, nil
		}
	}
	return "", errors.New("no JSON result in its output")
}

func lastLine(texts ...string) string {
	for _, text := range texts {
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			return last
		}
	}
	return "no output"
}

// Probe is what Probes found about one agent.
type Probe struct {
	Key       string
	Installed bool
	Missing   []string // flags ws passes that its help does not name
	Err       error    // the help could not be read
}

// Probes asks every installed agent of the table for its help and checks
// that it still names the flags ws passes.
func Probes(ctx context.Context) []Probe {
	var out []Probe
	for _, s := range specs {
		pr := Probe{Key: s.Key}
		cmd := loginShell(ctx, append([]string{"sh", "-c", `command -v "$0" >/dev/null || exit 127; exec "$0" "$@"`, s.Program}, s.help...))
		var stdout bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stdout
		err := cmd.Run()
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee) && ee.ExitCode() == 127:
		case err != nil:
			pr.Installed, pr.Err = true, fmt.Errorf("%s %s: %w", s.Program, strings.Join(s.help, " "), err)
		default:
			pr.Installed = true
			for _, flag := range s.needs {
				if !strings.Contains(stdout.String(), flag) {
					pr.Missing = append(pr.Missing, flag)
				}
			}
		}
		out = append(out, pr)
	}
	return out
}
