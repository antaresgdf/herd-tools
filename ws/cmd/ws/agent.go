package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"time"

	"herdr-tools/ws/internal/agent"
	"herdr-tools/ws/internal/compose"
	"herdr-tools/ws/internal/message"
)

const agentUsage = `usage: ws agent <command> [flags]

The agents ws knows the model and effort flags of.

commands:
  ls                     list them with suggested models and efforts (-json)
  argv -- RUN...         print RUN, the command that starts an agent, with the
                         flags of -agent, -model and -effort, as JSON
`

func (c *cli) agentCommand(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(c.stderr, agentUsage)
		if len(args) == 0 {
			return errUsage
		}
		return flag.ErrHelp
	}
	sub := map[string]func([]string) error{"ls": c.agentLs, "argv": c.agentArgv}
	cmd, ok := sub[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(c.stderr, "ws: unknown agent command %q\n\n%s", args[0], agentUsage)
		return errUsage
	}
	return cmd(args[1:])
}

func (c *cli) agentLs(args []string) error {
	fs := c.flags("agent ls", "[flags]")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if *asJSON {
		return c.printJSON(agent.Specs())
	}
	for _, s := range agent.Specs() {
		_, _ = fmt.Fprintf(c.stdout, "%s\t%s\tefforts %s\tmodels %s\n", s.Key, s.Name, strings.Join(s.Efforts, ","), strings.Join(s.Models, ","))
	}
	return nil
}

// profileFlags adds -agent, -model and -effort.
func profileFlags(fs *flag.FlagSet) *agent.Profile {
	p := &agent.Profile{}
	fs.StringVar(&p.Agent, "agent", "", "the agent's `key`, such as claude or codex")
	fs.StringVar(&p.Model, "model", "", "its `model`; empty: the agent's default")
	fs.StringVar(&p.Effort, "effort", "", "its effort `level`; empty: the agent's default")
	return p
}

func (c *cli) agentArgv(args []string) error {
	fs := c.flags("agent argv", "-agent KEY [-model M] [-effort E] -- RUN...")
	prof := profileFlags(fs)
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if prof.Agent == "" || fs.NArg() == 0 {
		return c.usageError(fs, "give -agent and, after --, the command that starts it")
	}
	argv, err := agent.Interactive(*prof, fs.Args())
	if err != nil {
		return err
	}
	return c.printJSON(argv)
}

// profileFlag is an agent profile as JSON, such as {"agent":"claude","model":"opus"};
// null clears it.
type profileFlag struct {
	set     bool
	profile *agent.Profile
}

func (f *profileFlag) String() string { return "" }

func (f *profileFlag) Set(s string) error {
	f.set = true
	if strings.TrimSpace(s) == "null" {
		f.profile = nil
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	dec.DisallowUnknownFields()
	var p agent.Profile
	if err := dec.Decode(&p); err != nil {
		return fmt.Errorf(`want JSON such as {"agent":"claude","model":"opus","effort":"high"}, or null: %w`, err)
	}
	f.profile = &p
	return nil
}

func (c *cli) repoAgents(args []string) error {
	fs := c.flags("repo agents", "[-task JSON] [-commit JSON]")
	var task, commit profileFlag
	fs.Var(&task, "task", `the agent of new tasks as JSON, such as {"agent":"claude","model":"opus","effort":"high"}; null clears it`)
	fs.Var(&commit, "commit", `the agent of commit messages as JSON; null clears it`)
	asJSON := fs.Bool("json", false, "print the project's repositories and agents as JSON")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return c.usageError(fs, "repo agents takes no arguments")
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	if task.set || commit.set {
		change := compose.AgentChange{Task: task.profile, Commit: commit.profile,
			ClearTask: task.set && task.profile == nil, ClearCommit: commit.set && commit.profile == nil}
		if p, err = compose.SetAgents(p.Root, change); err != nil {
			return err
		}
	}
	if *asJSON {
		return c.printListing(p, true)
	}
	a := p.Config.Agents
	show := func(name string, prof *agent.Profile) {
		text := "(not chosen)"
		if prof != nil {
			text = strings.Join(strings.Fields(prof.Agent+" "+prof.Model+" "+prof.Effort), " ")
		}
		_, _ = fmt.Fprintf(c.stdout, "%s\t%s\n", name, text)
	}
	if a == nil {
		show("task", nil)
		show("commit", nil)
		return nil
	}
	show("task", a.Task)
	show("commit", a.Commit)
	return nil
}

func (c *cli) message(args []string) error {
	f := c.repoFlags("message", "")
	hint := f.fs.String("hint", "", "what the change is about, in the author's words")
	defaultAgent := f.fs.String("default-agent", "", "the `agent` to ask when the project chooses none")
	timeout := f.fs.Duration("timeout", 2*time.Minute, "how long the agent may take")
	prof := profileFlags(f.fs)
	t, err := c.target(f, args)
	if err != nil {
		return err
	}
	p, err := c.project()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, *timeout)
	defer cancel()
	res, err := message.Suggest(ctx, p, t.Dir, message.Options{Hint: *hint, Profile: *prof, DefaultAgent: *defaultAgent})
	if err != nil {
		return err
	}
	if *f.asJSON {
		return c.printJSON(res)
	}
	_, _ = fmt.Fprintln(c.stdout, res.Message)
	return nil
}
