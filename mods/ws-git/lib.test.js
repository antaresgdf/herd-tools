import { test } from "node:test";
import assert from "node:assert/strict";
import { diffArgs, diffKey, diffTabName, liveRegistry, placeDiff } from "./difftabs.js";

const unstaged = { dir: "/p.tasks/t", repo: "api", path: "src/main.go", staged: false };
const staged = { ...unstaged, staged: true };
const commit = { dir: "/p.tasks/t", repo: "api", path: "src/main.go", hash: "0123456789abcdef" };

test("a diff reads the change ws diff names: staged, unstaged or a commit's", () => {
  assert.deepEqual(diffArgs(unstaged), ["diff", "--json", "-r", "api", "-worktree", "src/main.go"]);
  assert.deepEqual(diffArgs(staged), ["diff", "--json", "-r", "api", "-staged", "src/main.go"]);
  assert.deepEqual(diffArgs(commit), ["diff", "--json", "-r", "api", "0123456789abcdef", "src/main.go"]);
});

test("the staged, unstaged and committed changes of one file are different diffs", () => {
  const keys = new Set([unstaged, staged, commit, { ...unstaged, dir: "/p" }].map(diffKey));
  assert.equal(keys.size, 4);
  assert.equal(diffKey({ ...unstaged }), diffKey(unstaged));
});

test("the tab names the file and the side", () => {
  assert.equal(diffTabName(unstaged), "main.go (unstaged)");
  assert.equal(diffTabName(staged), "main.go (staged)");
  assert.equal(diffTabName(commit), "main.go (0123456)");
  assert.equal(diffTabName({ ...unstaged, path: "README.md" }), "README.md (unstaged)");
});

test("a diff already shown is selected, else the space's diff tab shows it, else a new tab opens", () => {
  const open = [{ pane: "p1", tab: "t1", key: diffKey(staged) }];
  assert.deepEqual(placeDiff(open, diffKey(staged)), { action: "select", pane: "p1", tab: "t1" });
  assert.deepEqual(placeDiff(open, diffKey(unstaged)), { action: "reuse", pane: "p1", tab: "t1" });
  assert.deepEqual(placeDiff([], diffKey(unstaged)), { action: "open" });
});

test("the registry forgets closed panes and records the pane given", () => {
  const registry = { p1: { key: "a" }, gone: { key: "b" } };
  assert.deepEqual(liveRegistry(registry, new Set(["p1", "p2"]), "p2", { key: "c" }), { p1: { key: "a" }, p2: { key: "c" } });
  assert.deepEqual(liveRegistry(undefined, new Set(["p1"])), {});
});

test("a diff of a tab from before diffs named their machine is not the same diff here", () => {
  const old = { ...unstaged }; // no machine
  assert.notEqual(diffKey(old), diffKey({ ...unstaged, machine: null }));
  assert.notEqual(diffKey(old), diffKey({ ...unstaged, machine: "vps" }));
});
