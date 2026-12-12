// Diff tabs: a file's change opens in a Herdr tab of the space, not in the
// narrow Repos panel. A space keeps one diff tab, as VS Code's preview: the
// next diff replaces what it shows, and a diff already shown is only selected.
// No herdr import: node tests load this file.
//
// A diff names what it shows: {machine, dir, repo, path, staged} for an
// uncommitted change (staged or not), {machine, dir, repo, path, hash} for a
// file of a commit. dir is the task or project root ws runs in, on machine
// (null: this computer).

// diffKey tells two diffs apart. A diff of a tab from before diffs named
// their machine has none (undefined): false keeps it apart from a diff here (null).
export function diffKey(d) {
  return JSON.stringify([d.machine === undefined ? false : d.machine, d.dir, d.repo, d.path, d.hash ?? (d.staged ? "staged" : "unstaged")]);
}

// sameRoot says whether a change of dir on machine touches diff d.
export function sameRoot(d, machine, dir) {
  return d.machine === machine && d.dir === dir;
}

// diffArgs is the ws command that reads the diff.
export function diffArgs(d) {
  const side = d.hash ? [d.hash] : [d.staged ? "-staged" : "-worktree"];
  return ["diff", "--json", "-r", d.repo, ...side, d.path];
}

// diffSide says which change the diff shows: the short commit, or staged or unstaged.
export function diffSide(d) {
  return d.hash ? d.hash.slice(0, 7) : d.staged ? "staged" : "unstaged";
}

// diffTabName is the tab's name: the file's and the side's.
export function diffTabName(d) {
  return `${d.path.slice(d.path.lastIndexOf("/") + 1)} (${diffSide(d)})`;
}

// placeDiff says where a diff goes in a space. open: the space's diff tabs,
// [{pane, tab, key}]. Returns {action: "select"} for the tab that shows it,
// else {action: "reuse"} for the space's diff tab, else {action: "open"}.
export function placeDiff(open, key) {
  const same = open.find((o) => o.key === key);
  if (same) return { action: "select", pane: same.pane, tab: same.tab };
  if (open.length > 0) return { action: "reuse", pane: open[0].pane, tab: open[0].tab };
  return { action: "open" };
}

// liveRegistry keeps the entries of the registry ({pane: {key}}) whose pane
// is still open, and sets pane's entry when entry is given.
export function liveRegistry(registry, livePanes, pane = null, entry = null) {
  const out = {};
  for (const [p, e] of Object.entries(registry ?? {})) if (livePanes.has(p)) out[p] = e;
  if (pane && entry) out[pane] = entry;
  return out;
}
