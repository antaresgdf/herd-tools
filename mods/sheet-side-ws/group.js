// Grouping of the sidebar's spaces, without Herdr: tested with `node --test`.
//
// A space in a ws project (`ws where`) goes into its project's group. The space
// opened at the project root heads the group; without one, a ghost row named
// after the project does. Under the head: the project's other spaces (its main
// checkouts), then its tasks, each task's spaces together. Spaces outside any
// project keep git's nesting: a linked worktree under its repo's main checkout.

/** @typedef {{ project: string, root: string, task: string, dir: string }} Where */
/** @typedef {{ repo: string, linked: boolean }} Git */
/**
 * @typedef {{ id: string, machine: string | null, cwd: string,
 *   ws: Where | null, git: Git | null }} Item
 */
/**
 * @typedef {{ kind: "space", id: string, depth: 0 | 1, group: string | null, head: boolean }
 *   | { kind: "ghost", group: string, project: string, root: string, machine: string | null }} Row
 */

// The group of a space in a ws project: its machine and project root.
export const groupKey = (machine, root) => JSON.stringify([machine ?? null, root]);

const trim = (path) => path.replace(/\/+$/, "");

/**
 * The rows to draw, in order, and the spaces' order they imply.
 * @param {Item[]} items spaces in their current order
 * @returns {{ rows: Row[], order: string[] }}
 */
export function arrange(items) {
  /** @type {Map<string, { first: Item, anchor: Item | null, own: Item[], tasks: Map<string, Item[]> }>} */
  const groups = new Map();
  for (const it of items) {
    if (!it.ws) continue;
    const key = groupKey(it.machine, it.ws.root);
    if (!groups.has(key)) groups.set(key, { first: it, anchor: null, own: [], tasks: new Map() });
    const g = groups.get(key);
    if (it.ws.task) {
      if (!g.tasks.has(it.ws.task)) g.tasks.set(it.ws.task, []);
      g.tasks.get(it.ws.task).push(it);
    } else if (!g.anchor && trim(it.cwd) === trim(it.ws.root)) g.anchor = it;
    else g.own.push(it);
  }

  // Git nesting, among spaces outside ws projects only.
  const plain = items.filter((it) => !it.ws);
  const mains = new Set(plain.filter((it) => it.git && !it.git.linked).map((it) => it.git.repo));
  const nested = (it) => !it.ws && it.git?.linked && mains.has(it.git.repo);
  /** @type {Map<string, Item[]>} */
  const worktrees = new Map();
  for (const it of plain) {
    if (!nested(it)) continue;
    if (!worktrees.has(it.git.repo)) worktrees.set(it.git.repo, []);
    worktrees.get(it.git.repo).push(it);
  }

  /** @type {Row[]} */
  const rows = [];
  const space = (it, depth, group, head = false) => rows.push({ kind: "space", id: it.id, depth, group, head });
  const placedRepos = new Set();
  for (const it of items) {
    if (it.ws) {
      const key = groupKey(it.machine, it.ws.root);
      const g = groups.get(key);
      if (g.first !== it) continue;
      const members = [...g.own, ...[...g.tasks.values()].flat()];
      if (g.anchor) space(g.anchor, 0, key, members.length > 0);
      else rows.push({ kind: "ghost", group: key, project: it.ws.project, root: it.ws.root, machine: it.machine ?? null });
      for (const m of members) space(m, 1, key);
      continue;
    }
    if (nested(it)) continue;
    space(it, 0, null);
    if (!it.git || it.git.linked || placedRepos.has(it.git.repo)) continue;
    placedRepos.add(it.git.repo);
    for (const k of worktrees.get(it.git.repo) ?? []) space(k, 1, null);
  }
  return { rows, order: rows.flatMap((r) => (r.kind === "space" ? [r.id] : [])) };
}

const URGENCY = { blocked: 4, done: 3, working: 2, idle: 1 };

/**
 * The most urgent status among a group's spaces: blocked > done > working > idle.
 * @param {(string | null | undefined)[]} statuses
 */
export function topStatus(statuses) {
  let top = null;
  for (const s of statuses) if ((URGENCY[s] ?? 0) > (URGENCY[top] ?? 0)) top = s;
  return top;
}
