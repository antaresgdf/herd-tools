import { test } from "node:test";
import assert from "node:assert/strict";
import { arrange, groupKey, topStatus } from "./group.js";

const ROOT = "/w/DRAIK";
const where = (task = "", root = ROOT) => ({
  project: root.split("/").pop(), root, task, dir: task ? `${root}.tasks/${task}` : root,
});
const item = (id, cwd, ws = null, git = null, machine = null) => ({ id, machine, cwd, ws, git });
const shape = ({ rows }) => rows.map((r) => (r.kind === "ghost" ? `ghost:${r.project}` : `${"  ".repeat(r.depth)}${r.id}${r.head ? "*" : ""}`));

test("tasks nest under the space at the project root", () => {
  const res = arrange([
    item("home", "/h"),
    item("t524", `${ROOT}.tasks/DRAIK-524`, where("DRAIK-524")),
    item("root", ROOT, where()),
    item("t530", `${ROOT}.tasks/DRAIK-530`, where("DRAIK-530")),
  ]);
  // The group stands where its first space stood.
  assert.deepEqual(shape(res), ["home", "root*", "  t524", "  t530"]);
  assert.deepEqual(res.order, ["home", "root", "t524", "t530"]);
  assert.ok(res.rows.slice(1).every((r) => r.group === groupKey(null, ROOT)));
});

test("a ghost row heads a project whose root is not open", () => {
  const res = arrange([item("t524", `${ROOT}.tasks/DRAIK-524`, where("DRAIK-524"))]);
  assert.deepEqual(shape(res), ["ghost:DRAIK", "  t524"]);
  assert.deepEqual(res.rows[0], { kind: "ghost", group: groupKey(null, ROOT), project: "DRAIK", root: ROOT, machine: null });
  assert.deepEqual(res.order, ["t524"]);
});

test("a project root alone is a plain row that keeps its group", () => {
  const res = arrange([item("root", `${ROOT}/`, where())]);
  assert.deepEqual(shape(res), ["root"]);
  assert.equal(res.rows[0].group, groupKey(null, ROOT));
});

test("main checkouts come before tasks, and a task's spaces stay together", () => {
  const res = arrange([
    item("a1", `${ROOT}.tasks/A/api`, where("A")),
    item("b", `${ROOT}.tasks/B`, where("B")),
    item("front", `${ROOT}/front`, where()),
    item("a2", `${ROOT}.tasks/A`, where("A")),
    item("root", ROOT, where()),
  ]);
  assert.deepEqual(shape(res), ["root*", "  front", "  a1", "  a2", "  b"]);
});

test("one project on two machines makes two groups", () => {
  const res = arrange([
    item("local", ROOT, where()),
    item("remote", ROOT, where(), null, "vps"),
    item("rtask", `${ROOT}.tasks/X`, where("X"), null, "vps"),
  ]);
  assert.deepEqual(shape(res), ["local", "remote*", "  rtask"]);
  assert.equal(res.rows[1].group, groupKey("vps", ROOT));
});

test("spaces outside projects keep git's worktree nesting", () => {
  const repo = '[null,"/c/app/.git"]';
  const res = arrange([
    item("wt", "/c/wt/fix", null, { repo, linked: true }),
    item("lone", "/c/other-wt", null, { repo: '[null,"/c/lib/.git"]', linked: true }),
    item("app", "/c/app", null, { repo, linked: false }),
    item("root", ROOT, where()),
  ]);
  assert.deepEqual(shape(res), ["lone", "app", "  wt", "root"]);
  assert.equal(res.rows[2].group, null);
});

test("a git worktree inside a task belongs to the project, not to git nesting", () => {
  const repo = '[null,"/w/DRAIK/front/.git"]';
  const res = arrange([
    item("main", `${ROOT}/front`, where(), { repo, linked: false }),
    item("task", `${ROOT}.tasks/T/front`, where("T"), { repo, linked: true }),
  ]);
  assert.deepEqual(shape(res), ["ghost:DRAIK", "  main", "  task"]);
});

test("an arranged order is stable", () => {
  const items = [
    item("t2", `${ROOT}.tasks/T2`, where("T2")),
    item("x", "/x"),
    item("root", ROOT, where()),
    item("t1", `${ROOT}.tasks/T1`, where("T1")),
  ];
  const first = arrange(items).order;
  const again = arrange(first.map((id) => items.find((it) => it.id === id))).order;
  assert.deepEqual(again, first);
});

test("topStatus picks the most urgent", () => {
  assert.equal(topStatus(["idle", "working", null]), "working");
  assert.equal(topStatus(["done", "blocked", "working"]), "blocked");
  assert.equal(topStatus([null, undefined]), null);
});
