// What the "+" menu offers below its agents, by where the active space is.
// In a ws project the person works with tasks (a branch in every repository
// of the project, made by `ws up`). Worktrees of one repository are not offered
// here: in a project they would bypass ws, and elsewhere the space's menu in
// the sidebar has them.
// No "herdr" import: node tests load this file.

// placeItems lists the rows: {id, label, icon, open}. open names the dialog
// main.js opens. ws is wsPlace() of the active space, or null.
export function placeItems({ ws }) {
  const row = (id, label, icon, open) => ({ id, label, icon, open });
  return [
    row("space", "New space…", "plus", "space"),
    ...(ws ? [
      row("task-new", "New task…", "branch", "task-new"),
      row("task-open", "Open task…", "branch", "task-open"),
      row("repos", "Repositories…", "layers", "repos"),
    ] : []),
  ];
}

// Rows are 31 px; the Terminal row, the agents' heading, the separator and the
// padding take ROWS_TOP. The menu grows with its rows up to MAX_HEIGHT and
// scrolls the agents past it.
const ROW = 31, ROWS_TOP = 74, MAX_HEIGHT = 491;

// menuHeight is the menu's height for agentRows rows of agents (at least one:
// the "Checking…" line) and placeRows rows below them.
export function menuHeight(agentRows, placeRows) {
  return Math.min(MAX_HEIGHT, ROWS_TOP + (Math.max(1, agentRows) + placeRows) * ROW);
}
