// What the Skills tab offers for `herdr-agents skills status`.
// No "herdr" import: node tests load it.

export const SKILLS = ["herdr-app", "herdr-core"];

// action is what a cell's button does for a state; null for no button.
export function action(state) {
  switch (state) {
    case "missing": return { verb: "install", label: "Install", args: [] };
    case "outdated": return { verb: "install", label: "Update", args: [] };
    case "installed": return { verb: "remove", label: "Remove", args: [] };
    case "modified": return { verb: "install", label: "Replace…", args: ["-force"], confirm: true };
    default: return null;
  }
}

// cliArgs are the herdr-agents arguments for a cell's action.
export const cliArgs = (act, skill, target) => ["skills", act.verb, "-skill", skill, "-target", target, ...act.args];

// rows turns the report into the tab's rows; names: agent key -> name.
export function rows(report, names, home) {
  const short = (dir) => (home && dir.startsWith(home) ? `~${dir.slice(home.length)}` : dir);
  return (report?.targets ?? []).map((t) => ({
    id: t.id,
    dir: short(t.dir),
    agents: t.agents.map((k) => names[k] ?? k),
    cells: SKILLS.map((skill) => ({ skill, state: t.skills[skill], action: action(t.skills[skill]) })),
  }));
}

// Actions runs one cell action at a time. A failure stays with its cell until
// the next action starts: reading the folders again does not clear it.
export class Actions {
  constructor() {
    this.busy = null; // "target/skill" while its action runs
    this.failed = null; // {key, message} of the last action that failed
  }

  // run starts task for the cell key; it resolves true when the task succeeded.
  async run(key, task) {
    this.busy = key;
    this.failed = null;
    try {
      await task();
      return true;
    } catch (e) {
      this.failed = { key, message: e?.message ?? String(e) };
      return false;
    } finally {
      this.busy = null;
    }
  }

  failure(key) {
    return this.failed?.key === key ? this.failed.message : null;
  }
}
