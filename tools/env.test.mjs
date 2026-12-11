// The mods' runner (shared/env.js) with Herdr's module faked: where the CLIs
// are missing or offer another API, it installs the pinned release first,
// here with the install script and on another machine with install -on.
import "./fakes/hooks.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fake as herdr } from "./fakes/herdr.mjs";
import { API, NOT_FOUND } from "../shared/tools.js";
import { RELEASE } from "../shared/release.js";
import { INSTALL } from "../shared/bootstrap.js";

// A fresh copy of env.js per test: it remembers its checks and installs, as a mod does while it runs.
let copies = 0;
const fresh = async () => (await import(`../shared/env.js?copy=${++copies}`)).tool;

// machines: name ("" here) -> {api}: the API its CLIs offer, or null when missing.
function fakeMachines(machines) {
  const ran = [];
  herdr.notes = [];
  herdr.shared = {};
  herdr.exec = async (cmd, argv, options = {}) => {
    const on = options.on ?? "";
    if (cmd === "sh" && argv[1] === INSTALL) {
      ran.push({ on, install: argv.slice(3) });
      machines[on].api = API;
      return { code: 0, stdout: "herdr-tools 0.6.0 installed\n", stderr: "" };
    }
    const [name, ...args] = argv.slice(2);
    ran.push({ on, name, args });
    if (name === "herdr-tools" && args[0] === "install" && args[1] === "-on") {
      machines[args[2]].api = API;
      return { code: 0, stdout: "", stderr: "" };
    }
    const m = machines[on];
    if (m.api === null) return { code: NOT_FOUND, stdout: "", stderr: "" };
    if (args[0] === "version") return { code: 0, stdout: JSON.stringify({ version: "x", api: m.api }), stderr: "" };
    return { code: 0, stdout: `${name} ran`, stderr: "" };
  };
  return ran;
}

test("a missing release is installed once, from the pinned URL and SHA-256, before the CLI runs", async () => {
  const ran = fakeMachines({ "": { api: null } });
  const tool = await fresh();
  const [a, b] = await Promise.all([tool("ws", ["status"]), tool("ws", ["ls"])]);
  assert.equal(a.stdout, "ws ran");
  assert.equal(b.stdout, "ws ran");
  const installs = ran.filter((r) => r.install);
  assert.deepEqual(installs, [{ on: "", install: [RELEASE.url, RELEASE.sums, RELEASE.version] }]);
  assert.deepEqual(herdr.notes.map((n) => n.level), ["info", "success"]);
  assert.deepEqual(herdr.shared["herdr-tools.installing"], {}, "the install lets the other mods speak again");
});

test("another machine gets the release in use here, through install -on", async () => {
  const ran = fakeMachines({ "": { api: API }, vps: { api: API - 1 } });
  const tool = await fresh();
  const r = await tool("ws", ["status"], { on: "vps" });
  assert.equal(r.stdout, "ws ran");
  assert.ok(ran.some((x) => x.on === "" && x.name === "herdr-tools" && x.args.join(" ") === "install -on vps"));
  assert.ok(!ran.some((x) => x.install), "this computer had the release already");
});

test("a failed install rejects with its last line and is tried again next time", async () => {
  fakeMachines({ "": { api: null } });
  const tool = await fresh();
  const exec = herdr.exec;
  herdr.exec = async (cmd, argv, options) =>
    argv[1] === INSTALL ? { code: 1, stdout: "", stderr: "herdr-tools: cannot download x\n" } : exec(cmd, argv, options);
  await assert.rejects(tool("herdr-agents", ["usage"]), /cannot download x/);
  assert.equal(herdr.notes.at(-1).level, "error");
  herdr.exec = exec;
  const r = await tool("herdr-agents", ["usage"]);
  assert.equal(r.stdout, "herdr-agents ran");
});

test("a mod that did not start the install stays quiet", async () => {
  fakeMachines({ "": { api: null } });
  const tool = await fresh();
  herdr.shared["herdr-tools.installing"] = { "": Date.now() };
  const r = await tool("herdr-tools", ["lsp", "ls"]);
  assert.equal(r.stdout, "herdr-tools ran", "it still installs: the script lets one run at a time");
  assert.deepEqual(herdr.notes, []);
});
