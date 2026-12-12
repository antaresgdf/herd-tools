// Programs on another machine (shared/machines.js): a copy of a mod runs at
// most AT_ONCE there, a machine Herdr reports unavailable is not asked, and
// herdr-core's refusals and lost connections say what happened.
import "./fakes/hooks.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fake as herdr } from "./fakes/herdr.mjs";

const { execOn, load, AT_ONCE, MachineAway, MachineBusy } = await import("../shared/machines.js");

// Execs wait until the test lets them finish: release() ends the oldest one.
function gatedExec() {
  const gates = [];
  const ran = [];
  herdr.exec = (cmd, args, options = {}) => {
    ran.push({ cmd, on: options.on ?? null });
    return new Promise((resolve) => gates.push(() => resolve({ code: 0, stdout: "", stderr: "" })));
  };
  return { ran, release: () => gates.shift()() };
}

const settle = () => new Promise((resolve) => setImmediate(resolve));

test("a copy runs at most AT_ONCE execs on a machine and the rest wait their turn", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  const { ran, release } = gatedExec();
  const runs = Array.from({ length: AT_ONCE + 2 }, () => execOn("git", ["status"], { on: "vps" }));
  await settle();
  assert.equal(ran.length, AT_ONCE);
  assert.deepEqual(load("vps"), { running: AT_ONCE, waiting: 2 });
  release();
  await settle();
  assert.equal(ran.length, AT_ONCE + 1, "a finished exec lets the next one start");
  while (ran.length < AT_ONCE + 2 || load("vps").running > 0) {
    release();
    await settle();
  }
  await Promise.all(runs);
  assert.deepEqual(load("vps"), { running: 0, waiting: 0 });
});

test("execs here and on other machines do not wait for a busy machine", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }, { name: "box", layout: "ready" }];
  const { ran, release } = gatedExec();
  const busy = Array.from({ length: AT_ONCE }, () => execOn("true", [], { on: "vps" }));
  const here = execOn("true", [], { on: null });
  const box = execOn("true", [], { on: "box" });
  await settle();
  assert.equal(ran.length, AT_ONCE + 2);
  for (let i = 0; i < AT_ONCE + 2; i++) release();
  await Promise.all([...busy, here, box]);
});

test("a machine Herdr reports unavailable is not asked", async () => {
  herdr.machines = [{ name: "vps", layout: "unavailable" }];
  const { ran } = gatedExec();
  await assert.rejects(execOn("git", ["status"], { on: "vps" }), (e) => e instanceof MachineAway && !e.lost && /vps is out of reach/.test(e.message));
  assert.equal(ran.length, 0);
});

test("a run whose machine went away meanwhile says the outcome is unknown", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.exec = async () => {
    herdr.machines = [{ name: "vps", layout: "unavailable" }];
    throw new Error("connection reset");
  };
  await assert.rejects(execOn("git", ["push"], { on: "vps" }), (e) => e instanceof MachineAway && e.lost && /what it did is unknown/.test(e.message));
  assert.deepEqual(load("vps"), { running: 0, waiting: 0 }, "the slot is given back");
});

test("herdr-core's 16-exec refusal, thrown or printed, says the machine is busy", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.exec = async () => { throw new Error("16 execs are running already"); };
  await assert.rejects(execOn("true", [], { on: "vps" }), MachineBusy);
  herdr.exec = async () => ({ code: 1, stdout: "", stderr: '{"error":{"kind":"unavailable","message":"16 execs are running already"}}' });
  await assert.rejects(execOn("true", [], { on: "vps" }), MachineBusy);
});

test("other failures pass through unchanged", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.exec = async () => { throw new Error("no such folder"); };
  await assert.rejects(execOn("true", [], { on: "vps", cwd: "/nope" }), /no such folder/);
  herdr.exec = async () => ({ code: 2, stdout: "", stderr: "fatal: not a git repository" });
  assert.equal((await execOn("git", ["status"], { on: "vps" })).code, 2);
});

test("a run that ends without an exception while its machine goes away says the outcome is unknown", async () => {
  herdr.machines = [{ name: "vps", layout: "ready" }];
  herdr.exec = async () => {
    herdr.machines = [{ name: "vps", layout: "unavailable" }];
    return { code: 255, stdout: "", stderr: "connection closed" };
  };
  await assert.rejects(execOn("git", ["rev-parse"], { on: "vps" }), (e) => e instanceof MachineAway && e.lost);
});
