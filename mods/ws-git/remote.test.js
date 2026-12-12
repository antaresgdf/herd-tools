// ws-git in a space on another machine: ws runs on that machine, and the
// diffs of one path on two machines are not the same diff.
import "../../tools/fakes/hooks.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fake as herdr } from "../../tools/fakes/herdr.mjs";
import { API, PINNED } from "./tools.js";
import { diffKey, sameRoot } from "./difftabs.js";

// After the hooks: ws.js imports "herdr".
const { ws, wsCall, wsJSON, RUN_TIMEOUT } = await import("./ws.js");

// Every exec lands here: {on, name, args, timeout}; ws answers its version and echoes the machine.
function fakeExec() {
  const ran = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (_cmd, argv, options = {}) => {
    // Another machine runs the release in use here: PINNED takes its version and mark first.
    const [name, ...rest] = argv.slice(2);
    const on = options.on ?? null;
    // Another machine runs the release by its version, this computer the one in use.
    assert.equal(argv[1] === PINNED, on !== null, `${on ?? "here"} runs ${argv[1] === PINNED ? "PINNED" : "SCRIPT"}`);
    const args = argv[1] === PINNED ? rest.slice(2) : rest;
    if (args[0] === "version") return { code: 0, stdout: JSON.stringify({ version: "x", api: API }), stderr: "" };
    ran.push({ on, name, args, timeout: options.timeout });
    return { code: 0, stdout: JSON.stringify({ on }), stderr: "" };
  };
  return ran;
}

test("ws runs on the machine it is given, and here for null", async () => {
  const ran = fakeExec();
  assert.deepEqual(await wsJSON("/home/me/shop", ["status", "--json"], { on: "vps" }), { on: "vps" });
  assert.deepEqual(await wsJSON("/home/me/shop", ["status", "--json"], { on: null }), { on: null });
  assert.deepEqual(await wsCall("/home/me/shop", ["commit", "-r", "api", "-m", "x"], { on: "vps" }), { ok: true });
  assert.deepEqual(ran.map((r) => [r.on, r.args.slice(0, 3).join(" ")]), [
    ["vps", "-C /home/me/shop status"],
    [null, "-C /home/me/shop status"],
    ["vps", "-C /home/me/shop commit"],
  ]);
});

test("a ws run without a timeout of its own gets one long enough for another machine", async () => {
  const ran = fakeExec();
  await ws("/p", ["status"], { on: "vps" });
  await ws("/p", ["fetch"], { on: "vps", timeout: 300_000 });
  assert.deepEqual(ran.map((r) => r.timeout), [RUN_TIMEOUT, 300_000]);
  assert.ok(RUN_TIMEOUT > 30_000, "longer than exec's default");
});

test("one path on two machines gives two diffs; a change touches the diffs of its machine only", () => {
  const change = { dir: "/home/me/shop", repo: "api", path: "main.go", staged: false };
  const here = { ...change, machine: null }, there = { ...change, machine: "vps" };
  assert.notEqual(diffKey(here), diffKey(there));
  assert.ok(sameRoot(there, "vps", "/home/me/shop"));
  assert.ok(!sameRoot(there, null, "/home/me/shop"));
  assert.ok(!sameRoot(here, "vps", "/home/me/shop"));
});

test("a failure on another machine names it, and a git sign-in failure says how to fix it there", async () => {
  const { explain, failureOn, commitAgent } = await import("./ws.js");
  assert.equal(explain("vps is out of reach: connect it again in the Spaces list.", "vps"), "vps is out of reach: connect it again in the Spaces list.", "a text that names the machine is not named again");
  assert.equal(explain("vps2 is out of reach", "vps"), "On vps: vps2 is out of reach", "another machine's name does not count");
  assert.equal(explain("api: error: rejected", "api"), "On api: api: error: rejected", "a repository named as the machine does not count");
  assert.equal(explain("installing herdr-tools on api: no space", "api"), "installing herdr-tools on api: no space");
  assert.equal(explain(explain("boom", "vps"), "vps"), "On vps: boom", "explained once");
  assert.equal(explain("Could not check its agents: vps is out of reach", "vps"), "Could not check its agents: vps is out of reach");
  assert.equal(explain("The connection to vps was lost.", "vps"), "The connection to vps was lost.");
  assert.equal(explain("cannot reach vps.example.com", "vps"), "On vps: cannot reach vps.example.com", "a host name is not the machine");
  assert.doesNotMatch(explain("npm ERR! Authentication failed: token expired", "vps"), /gh auth/, "not every authentication failure is git's");
  // git prints the sign-in failure first and "…and the repository exists." last.
  const clone = { code: 128, stdout: "", stderr: "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n" };
  assert.match(failureOn(clone, "vps"), /^On vps: and the repository exists\. git on vps signs in with that machine's own keys/);
  assert.equal(failureOn(clone, null), "and the repository exists.");
  // A key that waits for its passphrase is not a missing one: git's own words about access follow ws's.
  const locked = "api: error: git pull --quiet --ff-only (in /shop/api): the SSH key /home/me/.ssh/id_rsa was not unlocked within 10s: its agent asks for the passphrase on this machine's own screen";
  const said = explain("some repositories failed.", "vps", `${locked}\nfatal: Could not read from remote repository.\n`);
  assert.equal(said, "On vps: some repositories failed. Enter its passphrase in the dialog, or run ssh-add in a terminal on vps, then try again.");
  assert.equal(commitAgent(null, "claude"), "claude", "here, Agents settings' own default");
  assert.equal(commitAgent([{ key: "claude", installed: true }], "claude"), "claude");
  assert.equal(commitAgent([{ key: "claude", installed: false }, { key: "codex", installed: true }], "claude"), null, "not installed there: ws asks the project's agent or says none");
  assert.equal(commitAgent([], null), null);
  assert.equal(explain("nothing is staged", null), "nothing is staged");
  assert.equal(explain("nothing is staged", "vps"), "On vps: nothing is staged");
  const push = explain("api: error: git@github.com: Permission denied (publickey).", "vps");
  assert.match(push, /^On vps: api: error: .*Permission denied/);
  assert.match(push, /git on vps signs in with that machine's own keys/);
  assert.match(explain("fatal: could not read Username for 'https://github.com': terminal prompts disabled", "vps"), /gh auth setup-git/);
});

// A cx whose spawned tasks the test can wait for.
function fakeCx() {
  const tasks = [];
  return { cx: { spawn: (fn) => { const p = fn(cxRef.cx); tasks.push(p); return p; }, notify() {} }, done: () => Promise.all(tasks) };
}
const cxRef = { cx: null };

test("a new space goes to another machine Herdr reaches, and Browse… lists that machine's folders", async () => {
  herdr.machines = [{ name: null, layout: "ready" }, { name: "vps", layout: "ready" }, { name: "old", layout: "unavailable" }];
  herdr.props = { dir: "/Users/me/Work" };
  const { NewSpace } = await import("./space.js");
  const dialog = new NewSpace({ focus() {} });
  assert.deepEqual(dialog.reachable(), [null, "vps"], "a machine Herdr cannot reach is not offered");
  const f = fakeCx();
  cxRef.cx = f.cx;
  dialog.pick("vps", f.cx);
  assert.equal(dialog.folder.value(), "~", "another machine's folders start at its home");
  const listing = { dir: "/home/me", parent: "/home", folders: [{ name: "shop", git: false, ws: true }], limited: false };
  const ran = [];
  herdr.exec = async (_cmd, argv, options = {}) => {
    const [, ...rest] = argv.slice(2);
    const args = argv[1] === PINNED ? rest.slice(2) : rest;
    if (args[0] === "version") return { code: 0, stdout: JSON.stringify({ version: "x", api: API }), stderr: "" };
    ran.push({ on: options.on ?? null, args });
    return { code: 0, stdout: JSON.stringify(listing), stderr: "" };
  };
  await dialog.browse(f.cx);
  await f.done();
  assert.deepEqual(ran, [{ on: "vps", args: ["fs", "ls", "--", "~"] }]);
  assert.equal(dialog.folder.value(), "/home/me", "the folder becomes the machine's absolute one");
  assert.deepEqual(dialog.listing.folders.map((x) => x.name), ["shop"]);
});

test("a folder opened without ws on another machine is made absolute there first", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.props = { dir: "~/shop", machine: "vps" };
  herdr.ran = [];
  const { NewSpace } = await import("./space.js");
  const dialog = new NewSpace({ focus() {} });
  const ran = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    ran.push({ cmd, argv, on: options.on ?? null });
    return { code: 0, stdout: "/home/me/shop\n", stderr: "" };
  };
  const f = fakeCx();
  cxRef.cx = f.cx;
  dialog.openPlain(f.cx);
  await f.done();
  assert.equal(ran.length, 1);
  assert.equal(ran[0].on, "vps");
  assert.deepEqual(ran[0].argv.slice(-1), ["shop"], "~/ counts from the machine's home, where exec starts");
  assert.deepEqual(herdr.ran.find((r) => r.name === "space.new")?.args, { name: "shop", folder: "/home/me/shop", machine: "vps" });
});

test("a listing that comes after the path was typed over keeps the typed path; one after another machine was picked does not land", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }, { name: "box", layout: "ready" }];
  herdr.props = { dir: "~", machine: "vps" };
  const { NewSpace } = await import("./space.js");
  const dialog = new NewSpace({ focus() {} });
  let answer;
  herdr.exec = (_cmd, argv) => {
    if (argv.includes("version")) return Promise.resolve({ code: 0, stdout: JSON.stringify({ version: "x", api: API }), stderr: "" });
    return new Promise((resolve) => { answer = resolve; });
  };
  const f = fakeCx();
  cxRef.cx = f.cx;
  dialog.list("~", f.cx);
  await new Promise((r) => setImmediate(r));
  dialog.folder.set_value("/srv/typed");
  answer({ code: 0, stdout: JSON.stringify({ dir: "/home/me", parent: "/home", folders: [], limited: false }), stderr: "" });
  await f.done();
  assert.equal(dialog.folder.value(), "/srv/typed", "the typed path stays");
  dialog.list("~", f.cx);
  await new Promise((r) => setImmediate(r));
  dialog.pick("box", f.cx);
  answer({ code: 1, stdout: "", stderr: "herdr-tools: vps: boom\n" });
  await f.done();
  assert.equal(dialog.error, null, "vps's failure does not show once box is picked");
  assert.equal(dialog.listingBusy, false);
});

// reposPanel is the Repos panel with its runs held back until the test answers them.
async function reposPanel() {
  const { default: WsGit } = await import("./main.js");
  const panel = Object.create(WsGit.prototype);
  const tasks = [], runs = [];
  const cx = { spawn: (fn) => { const p = fn(cx); tasks.push(p); return p; }, notify() {}, timer: { every() {} } };
  herdr.shared = {};
  herdr.notes = [];
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.exec = (_cmd, argv, options = {}) => {
    if (argv.includes("version")) return Promise.resolve({ code: 0, stdout: JSON.stringify({ version: "x", api: API }), stderr: "" });
    return new Promise((resolve) => runs.push({ on: options.on ?? null, args: argv.slice(argv.indexOf("-C")), answer: (stdout, code = 0) => resolve({ code, stdout, stderr: "" }) }));
  };
  const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
  const at = (machine, folder) => {
    herdr.spaces = [{ id: machine ?? "here", machine, folder, tabs: [], active: true }];
    herdr.focused = { space: machine ?? "here", pane: "p", terminal: "t", cwd: folder, machine };
    panel.renderPanel(cx);
  };
  panel.initPanel(cx);
  return { panel, cx, runs, settle, at };
}
const report = (dir) => JSON.stringify({ dir, project: "shop", task: "", repos: [] });

test("a move to another machine drops the last place's report at once: no Push goes to the place left", async () => {
  const { panel, cx, runs, settle, at } = await reposPanel();
  at(null, "/shop");
  await settle();
  runs[0].answer(report("/shop"));
  await settle();
  assert.equal(panel.report.dir, "/shop");
  at("vps", "/shop");
  assert.equal(panel.report, null);
  panel.op("push", cx);
  await settle();
  assert.deepEqual(runs.map((r) => [r.on, r.args.slice(2).join(" ")]), [[null, "status --json"], ["vps", "status --json"]], "nothing is pushed while the new place loads");
  // History asked for meanwhile waits for that report, and is the machine's.
  herdr.shared["ws-git.history"] = { repo: null, at: 1 };
  at("vps", "/shop");
  assert.equal(panel.nav, null);
  runs[1].answer(report("/shop"));
  await settle();
  at("vps", "/shop");
  assert.equal(panel.nav.machine, "vps");
  await settle();
  assert.ok(runs.length > 2 && runs.slice(2).every((r) => r.on === "vps"), "its screens ask that machine");
  herdr.focused = null;
});

test("a status that comes after the move does not land on the same path of another machine", async () => {
  const { panel, runs, settle, at } = await reposPanel();
  at(null, "/shop");
  await settle();
  at("vps", "/shop");
  await settle();
  runs[0].answer(report("/shop"));
  await settle();
  assert.equal(panel.report, null);
  runs[1].answer(report("/shop"));
  await settle();
  assert.equal(panel.report.dir, "/shop");
  herdr.focused = null;
});

test("a run that waited for a locked key opens the passphrase dialog, and runs again once it is unlocked", async () => {
  const { panel, cx, runs, settle, at } = await reposPanel();
  at("vps", "/shop");
  await settle();
  runs[0].answer(report("/shop"));
  await settle();
  herdr.overlays = [];
  panel.op("pull", cx);
  await settle();
  runs[1].answer("api: error: git pull (in /shop/api): the SSH key /home/me/.ssh/id_rsa was not unlocked within 10s: its agent asks\n", 1);
  await settle();
  assert.equal(herdr.overlays.length, 1);
  assert.deepEqual(herdr.overlays[0].props, { view: "unlock", machine: "vps", key: "/home/me/.ssh/id_rsa", again: { dir: "/shop", op: "pull" } });
  runs[2].answer(report("/shop"));
  await settle();
  const pulls = () => runs.filter((r) => r.args.includes("pull")).length;
  // A key of another machine or project: not this panel's run.
  herdr.shared["ws-git.unlocked"] = { machine: "box", again: { dir: "/shop", op: "pull" }, at: 1 };
  at("vps", "/shop");
  herdr.shared["ws-git.unlocked"] = { machine: "vps", again: null, at: 2 };
  at("vps", "/shop");
  await settle();
  assert.equal(pulls(), 1);
  herdr.shared["ws-git.unlocked"] = { machine: "vps", again: { dir: "/shop", op: "pull" }, at: 3 };
  at("vps", "/shop");
  at("vps", "/shop");
  await settle();
  assert.equal(pulls(), 2, "once");
  herdr.focused = null;
});

test("the passphrase goes to herdr-tools through one local connection, and is in no argument, shared state or message", async () => {
  const { createServer } = await import("node:net");
  const { UnlockKey } = await import("./unlock.js");
  const answers = [{ ok: false, error: "the passphrase is wrong: неверно" }, { ok: true }];
  const got = [];
  const server = createServer((socket) => {
    let text = "";
    socket.on("data", (d) => {
      text += d;
      if (text.split("\n").length < 3) return;
      got.push(text);
      socket.end(JSON.stringify(answers[got.length - 1]) + "\n");
    });
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", () => r()));
  const ran = fakeExec();
  const exec = herdr.exec;
  herdr.exec = async (cmd, argv, options) => {
    const r = await exec(cmd, argv, options);
    return argv.includes("unlock") ? { ...r, stdout: JSON.stringify({ port: /** @type {any} */ (server.address()).port, token: "TOKEN" }) } : r;
  };
  herdr.closed = [];
  herdr.props = { machine: "vps", key: "/home/me/.ssh/id_rsa", again: { dir: "/shop", op: "pull" }, overlay: "7" };
  const dialog = new UnlockKey({});
  assert.equal(/** @type {any} */ (dialog.input).masked, true);
  const f = fakeCx();
  cxRef.cx = f.cx;
  dialog.submit(f.cx); // nothing typed
  assert.equal(dialog.busy, false);
  for (const secret of ["wrong пароль", "right пароль"]) {
    dialog.input.set_value(secret);
    dialog.submit(f.cx);
    assert.equal(dialog.input.value(), "", "the field is empty at once");
    await f.done();
    if (secret.startsWith("wrong")) {
      assert.equal(dialog.error, "the passphrase is wrong: неверно");
      assert.deepEqual(herdr.closed, [], "it asks again");
    }
  }
  server.close();
  assert.deepEqual(got, ["TOKEN\nwrong пароль\n", "TOKEN\nright пароль\n"]);
  assert.deepEqual(herdr.closed, ["7"]);
  assert.deepEqual(ran.map((r) => [r.on, r.args]), [[null, ["unlock", "-on", "vps", "/home/me/.ssh/id_rsa"]], [null, ["unlock", "-on", "vps", "/home/me/.ssh/id_rsa"]]]);
  const { at, ...unlocked } = herdr.shared["ws-git.unlocked"];
  assert.ok(at);
  assert.deepEqual(unlocked, { machine: "vps", again: { dir: "/shop", op: "pull" } });
  assert.doesNotMatch(JSON.stringify([herdr.shared, herdr.notes, herdr.overlays, ran]), /пароль/);
  herdr.props = {};
});

test("what a push left behind prints is not the next place's; its failure is still said", async () => {
  const { panel, cx, runs, settle, at } = await reposPanel();
  at("vps", "/shop");
  await settle();
  runs[0].answer(report("/shop"));
  await settle();
  panel.op("push", cx);
  await settle();
  at(null, "/shop");
  runs[1].answer("api: error: rejected\n", 1);
  await settle();
  assert.deepEqual(panel.output, []);
  assert.equal(herdr.notes.length, 1);
  assert.equal(herdr.notes[0].title, "ws push in vps:/shop");
  assert.match(herdr.notes[0].body, /api: error: rejected/);
  herdr.focused = null;
});

test("the texts typed for a repository stay with it: another machine's, project's or repository's fields have their own", async () => {
  const { Drafts } = await import("./drafts.js");
  const { Nav } = await import("./history.js");
  const { InputState } = await import("gpui-base");
  const names = ["commit", "tagName", "tagMessage", "origin"];
  const drafts = new Drafts(Object.fromEntries(names.map((n) => [n, InputState.new()])));
  const cx = { spawn() {}, notify() {} };
  const open = (machine, dir, repo) => new Nav({ dir, machine, inTask: false, drafts, ws: async () => ({}), call: async () => ({ ok: true }), close() {} }, Nav.repo(repo, false), cx);
  const here = open(null, "/shop", "api");
  here.inputs.commit.set_value("local message");
  here.inputs.tagName.set_value("v1");
  for (const [machine, dir, repo] of [["vps", "/shop", "api"], [null, "/other", "api"], [null, "/shop", "web"]]) {
    const nav = open(machine, dir, repo);
    assert.deepEqual(names.map((n) => nav.inputs[n].value()), ["", "", "", ""], `${machine} ${dir} ${repo}`);
    nav.inputs.commit.set_value(`for ${repo} of ${dir} on ${machine}`);
  }
  // What ends after the panel moved on lands in its own repository's text.
  here.draft("api").set("commit", "written by the agent");
  assert.equal(drafts.inputs.commit.value(), "for web of /shop on null");
  const back = open(null, "/shop", "api");
  assert.equal(back.inputs.commit.value(), "written by the agent");
  assert.equal(back.inputs.tagName.value(), "v1");
  // From the log of all repositories a commit's screen shows its repository's texts.
  const log = new Nav({ dir: "/shop", machine: "vps", inTask: false, drafts, ws: async () => ({}), call: async () => ({ ok: true }), close() {} }, Nav.log(false), cx);
  log.push({ kind: "commit", repo: "api", hash: "abc" }, cx);
  assert.equal(log.inputs.commit.value(), "for api of /shop on vps");
  // Back from a screen of another repository: the one shown has its own again.
  log.stack = [Nav.repo("web", false)];
  log.push({ kind: "commit", repo: "api", hash: "abc" }, cx);
  log.back(cx);
  assert.equal(log.inputs.commit.value(), "");
});
