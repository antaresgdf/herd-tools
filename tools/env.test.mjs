// The mods' runner (shared/env.js) with Herdr's module faked: where the CLIs
// are missing or offer another API, it installs the pinned release first,
// here with the install script and on another machine with install -on.
import "./fakes/hooks.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fake as herdr } from "./fakes/herdr.mjs";
import { API, NOT_FOUND, PINNED } from "../shared/tools.js";
import { RELEASE } from "../shared/release.js";
import { INSTALL } from "../shared/bootstrap.js";

// A fresh copy of env.js per test: it remembers its checks and installs, as a mod does while it runs.
let copies = 0;
const fresh = async () => (await import(`../shared/env.js?copy=${++copies}`)).tool;
const { RETRY_AFTER } = await import("../shared/env.js");

// The release in use here, which other machines run by its version.
const HERE = "1.2.3";

// machines: name ("" here) -> {api, versions}: the API the CLIs offer here
// (null: missing); the releases another machine has (a Set of versions).
function fakeMachines(machines) {
  const ran = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    if (cmd === "sh" && argv[1] === INSTALL) {
      ran.push({ on, install: argv.slice(3) });
      machines[on].api = API;
      return { code: 0, stdout: "herdr-tools 0.6.0 installed\n", stderr: "" };
    }
    let [name, ...args] = argv.slice(2);
    let pin = null;
    if (argv[1] === PINNED) {
      pin = { version: args[0], mark: args[1] === "mark" };
      args = args.slice(2);
    }
    ran.push({ on, name, args, pin });
    if (name === "herdr-tools" && args[0] === "install" && args[1] === "-on") {
      if (machines[args[2]].fail) return { code: 1, stdout: "", stderr: "herdr-tools: vps: no space left\n" };
      machines[args[2]].versions.add(HERE);
      return { code: 0, stdout: "", stderr: "" };
    }
    const m = machines[on];
    if (on === "" ? m.api === null : !m.versions.has(pin?.version)) return { code: NOT_FOUND, stdout: "", stderr: "" };
    if (args[0] === "version") return { code: 0, stdout: JSON.stringify({ version: on === "" ? HERE : pin.version, api: on === "" ? m.api : API }), stderr: "" };
    return { code: 0, stdout: `${name} ran`, stderr: "" };
  };
  return ran;
}

test("a missing release is installed once, from the pinned URL and SHA-256, before the CLI runs", async () => {
  const ran = fakeMachines({ "": { api: null } });
  const tool = await fresh();
  const [a, b] = await Promise.all([tool("ws", ["status"], { on: null }), tool("ws", ["ls"], { on: null })]);
  assert.equal(a.stdout, "ws ran");
  assert.equal(b.stdout, "ws ran");
  const installs = ran.filter((r) => r.install);
  assert.deepEqual(installs, [{ on: "", install: [RELEASE.url, RELEASE.sums, RELEASE.version] }]);
  assert.deepEqual(herdr.notes.map((n) => n.level), ["info", "success"]);
  assert.deepEqual(herdr.shared["herdr-tools.installing"], {}, "the install lets the other mods speak again");
});

test("another machine runs the release in use here, by its version, installed there through install -on", async () => {
  const ran = fakeMachines({ "": { api: API }, vps: { versions: new Set(["0.6.0"]) } });
  const tool = await fresh();
  const r = await tool("ws", ["status"], { on: "vps" });
  assert.equal(r.stdout, "ws ran");
  assert.ok(ran.some((x) => x.on === "" && x.name === "herdr-tools" && x.args.join(" ") === "install -on vps"));
  assert.ok(!ran.some((x) => x.install), "this computer had the release already");
  const there = ran.filter((x) => x.on === "vps");
  assert.ok(there.every((x) => x.pin?.version === HERE), "every run there names the version in use here");
  assert.ok(there.filter((x) => x.args[0] === "version").every((x) => x.pin.mark), "the checks mark the release used there");
  assert.ok(there.filter((x) => x.args[0] !== "version").every((x) => !x.pin.mark), "other runs do not");
  assert.equal(herdr.notes.find((n) => n.level === "success").body, `herdr-tools ${HERE} is installed on vps.`);
});

test("a machine that has the release in use here gets nothing sent", async () => {
  const ran = fakeMachines({ "": { api: API }, vps: { versions: new Set([HERE, "0.6.0"]) } });
  const tool = await fresh();
  assert.equal((await tool("ws", ["status"], { on: "vps" })).stdout, "ws ran");
  assert.ok(!ran.some((x) => x.args?.[0] === "install"));
});

test("a release gone from a machine after its check is installed there again, once", async () => {
  const machines = { "": { api: API }, vps: { versions: new Set([HERE]) } };
  const ran = fakeMachines(machines);
  const tool = await fresh();
  await tool("ws", ["status"], { on: "vps" });
  machines.vps.versions.clear(); // rebuilt
  const r = await tool("ws", ["status"], { on: "vps" });
  assert.equal(r.stdout, "ws ran");
  assert.equal(ran.filter((x) => x.args?.[0] === "install").length, 1);
});

test("a failed install rejects with its last line, waits before the next try, then tries again", async () => {
  const machines = { "": { api: API }, vps: { versions: new Set(), fail: true } };
  const ran = fakeMachines(machines);
  const tool = await fresh();
  await assert.rejects(tool("ws", ["status"], { on: "vps" }), /no space left \(by hand: herdr-tools install -on vps\)/);
  assert.equal(herdr.notes.filter((n) => n.level === "error").length, 1);
  await assert.rejects(tool("ws", ["status"], { on: "vps" }), /no space left/);
  assert.equal(ran.filter((x) => x.args?.[0] === "install").length, 1, "no new try within the pause");
  assert.equal(herdr.notes.filter((n) => n.level === "error").length, 1, "and no new notification");
  const now = Date.now;
  Date.now = () => now() + RETRY_AFTER[0] + 1;
  try {
    machines.vps.fail = false;
    assert.equal((await tool("ws", ["status"], { on: "vps" })).stdout, "ws ran");
  } finally {
    Date.now = now;
  }
  assert.equal(ran.filter((x) => x.args?.[0] === "install").length, 2);
});

test("a mod that did not start the install stays quiet", async () => {
  fakeMachines({ "": { api: null } });
  const tool = await fresh();
  herdr.shared["herdr-tools.installing"] = { "": Date.now() };
  const r = await tool("herdr-tools", ["lsp", "ls"], { on: null });
  assert.equal(r.stdout, "herdr-tools ran", "it still installs: the script lets one run at a time");
  assert.deepEqual(herdr.notes, []);
});

test("checks of two CLIs that find a machine without the release at once install it once", async () => {
  const ran = fakeMachines({ "": { api: API }, vps: { versions: new Set() } });
  const tool = await fresh();
  const [a, b] = await Promise.all([tool("ws", ["status"], { on: "vps" }), tool("herdr-agents", ["usage"], { on: "vps" })]);
  assert.equal(a.stdout, "ws ran");
  assert.equal(b.stdout, "herdr-agents ran");
  assert.equal(ran.filter((x) => x.args?.[0] === "install").length, 1);
});

test("a program's own exit code 127 is its answer, not a missing release", async () => {
  const ran = fakeMachines({ "": { api: API }, vps: { versions: new Set([HERE]) } });
  const tool = await fresh();
  await tool("ws", ["status"], { on: "vps" });
  const exec = herdr.exec;
  herdr.exec = async (cmd, argv, options) => (argv.includes("run-setup") ? { code: NOT_FOUND, stdout: "", stderr: "sh: npm: not found\n" } : exec(cmd, argv, options));
  const r = await tool("ws", ["run-setup"], { on: "vps" });
  assert.equal(r.code, NOT_FOUND);
  assert.equal(ran.filter((x) => x.args?.[0] === "install").length, 0);
});

test("a release gone from a machine is replaced by the one in use here now, not the one of the first check", async () => {
  let here = "1.2.3";
  const there = new Set(["1.2.3"]);
  const installs = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    let [name, ...args] = argv.slice(2);
    let pin = null;
    if (argv[1] === PINNED) { pin = args[0]; args = args.slice(2); }
    if (name === "herdr-tools" && args[0] === "install") { installs.push(here); there.add(here); return { code: 0, stdout: "", stderr: "" }; }
    if (on === "") return args[0] === "version" ? { code: 0, stdout: JSON.stringify({ version: here, api: API }), stderr: "" } : { code: 0, stdout: "ran", stderr: "" };
    if (!there.has(pin)) return { code: NOT_FOUND, stdout: "", stderr: "" };
    return args[0] === "version" ? { code: 0, stdout: JSON.stringify({ version: pin, api: API }), stderr: "" } : { code: 0, stdout: `ran ${pin}`, stderr: "" };
  };
  const tool = await fresh();
  assert.equal((await tool("ws", ["status"], { on: "vps" })).stdout, "ran 1.2.3");
  here = "1.2.4"; // make install here while Herdr runs
  there.clear(); // and the machine lost its release
  assert.equal((await tool("ws", ["status"], { on: "vps" })).stdout, "ran 1.2.4");
  assert.deepEqual(installs, ["1.2.4"]);
});

test("rg on a machine whose release went is run again after the release is put back", async () => {
  const there = new Set([HERE]);
  const installs = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    let [name, ...args] = argv.slice(2);
    let pin = null;
    if (argv[1] === PINNED) { pin = args[0]; args = args.slice(2); }
    if (name === "herdr-tools" && args[0] === "install") { installs.push(args[2]); there.add(HERE); return { code: 0, stdout: "", stderr: "" }; }
    if (on === "") return args[0] === "version" ? { code: 0, stdout: JSON.stringify({ version: HERE, api: API }), stderr: "" } : { code: 0, stdout: "", stderr: "" };
    if (!there.has(pin)) return { code: NOT_FOUND, stdout: "", stderr: "" };
    return args[0] === "version" ? { code: 0, stdout: JSON.stringify({ version: pin, api: API }), stderr: "" } : { code: 0, stdout: `${name} found`, stderr: "" };
  };
  const { rg } = await import(`../shared/env.js?copy=${++copies}`);
  assert.equal((await rg(["x"], { on: "vps" })).stdout, "rg found");
  there.clear();
  assert.equal((await rg(["x"], { on: "vps" })).stdout, "rg found");
  assert.deepEqual(installs, ["vps"]);
});

test("an install that runs but leaves the release missing waits before the next try", async () => {
  const installs = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    let [name, ...args] = argv.slice(2);
    if (argv[1] === PINNED) args = args.slice(2);
    if (name === "herdr-tools" && args[0] === "install") { installs.push(1); return { code: 0, stdout: "", stderr: "" }; }
    if (on === "") return args[0] === "version" ? { code: 0, stdout: JSON.stringify({ version: HERE, api: API }), stderr: "" } : { code: 0, stdout: "", stderr: "" };
    return { code: NOT_FOUND, stdout: "", stderr: "" }; // the install there did not help
  };
  const tool = await fresh();
  await Promise.all([assert.rejects(tool("ws", ["status"], { on: "vps" })), assert.rejects(tool("herdr-agents", ["x"], { on: "vps" }))]);
  await assert.rejects(tool("ws", ["status"], { on: "vps" }));
  assert.equal(installs.length, 1, "one install, then the wait");
  // The waits grow: 1 minute, then 5. One install that two checks waited on counts once.
  const now = Date.now;
  let t = now();
  Date.now = () => t;
  try {
    t += RETRY_AFTER[0] + 1;
    await assert.rejects(tool("ws", ["status"], { on: "vps" }));
    assert.equal(installs.length, 2, "tried again after the first wait");
    t += RETRY_AFTER[0] + 1;
    await assert.rejects(tool("ws", ["status"], { on: "vps" }));
    assert.equal(installs.length, 2, "the second wait is longer");
    t += RETRY_AFTER[1];
    await assert.rejects(tool("ws", ["status"], { on: "vps" }));
    assert.equal(installs.length, 3);
  } finally {
    Date.now = now;
  }
});

// rgGone: herdr-tools answers here and on vps, and rg is missing where "gone" says ("" here).
function rgGone(gone, helps = true) {
  const installs = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.machines = [];
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    if (argv[1] === INSTALL) { installs.push(""); if (helps) gone.delete(""); return { code: 0, stdout: "", stderr: "" }; }
    let [name, ...args] = argv.slice(2);
    if (argv[1] === PINNED) args = args.slice(2);
    if (name === "herdr-tools" && args[0] === "install") { installs.push(args[2]); if (helps) gone.delete(args[2]); return { code: 0, stdout: "", stderr: "" }; }
    if (name === "rg") return gone.has(on) ? { code: NOT_FOUND, stdout: "", stderr: "" } : { code: 0, stdout: "rg found", stderr: "" };
    return { code: 0, stdout: JSON.stringify({ version: HERE, api: API }), stderr: "" };
  };
  return installs;
}

test("a release that lost only its rg is put back, here and on a machine", async () => {
  for (const on of [null, "vps"]) {
    const installs = rgGone(new Set([on ?? ""]));
    const { rg } = await import(`../shared/env.js?copy=${++copies}`);
    assert.equal((await rg(["x"], { on })).stdout, "rg found");
    assert.deepEqual(installs, [on ?? ""]);
  }
});

test("an install that does not bring rg back is not run at every search", async () => {
  const installs = rgGone(new Set(["vps"]), false);
  const { rg } = await import(`../shared/env.js?copy=${++copies}`);
  await assert.rejects(rg(["x"], { on: "vps" }), /rg/);
  const now = Date.now;
  Date.now = () => now() + 1000;
  try {
    await assert.rejects(rg(["x"], { on: "vps" }), /rg/);
  } finally {
    Date.now = now;
  }
  assert.deepEqual(installs, ["vps"]);
});
