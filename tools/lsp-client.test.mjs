// The code mod's LSP client (mods/code/lsp.js) with Herdr's modules faked:
// what it does when the Node runtime or a server is missing, and on dispose.
import "./fakes/hooks.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fake as herdr } from "./fakes/herdr.mjs";
import { fake as websocket } from "./fakes/websocket.mjs";
import { API } from "../shared/tools.js";

const { LspClient } = await import("../mods/code/lsp.js");

class Socket {
  constructor() {
    this.written = [];
    this.closed = false;
    this.waiting = null;
  }
  read() {
    return new Promise((resolve, reject) => { this.waiting = { resolve, reject }; });
  }
  async write(text) {
    this.written.push(JSON.parse(text));
  }
  async close() {
    this.closed = true;
    this.waiting?.reject(new Error("closed"));
  }
}

// A machine where herdr-tools answers version, lsp ensure and lsp install.
function machine({ node = false } = {}) {
  const m = { node, installs: [], ensures: 0 };
  herdr.exec = async (_cmd, argv) => {
    const [name, ...args] = argv.slice(2);
    if (args[0] === "version") return { code: 0, stdout: JSON.stringify({ version: "t", api: API }), stderr: "" };
    if (name === "herdr-tools" && args.join(" ") === "lsp ensure") {
      m.ensures++;
      return m.node ? { code: 0, stdout: JSON.stringify({ port: 1, token: "t" }), stderr: "" } : { code: 3, stdout: "", stderr: "herdr-tools: not installed" };
    }
    if (name === "herdr-tools" && args[0] === "lsp" && args[1] === "install") {
      m.installs.push(args[2]);
      m.node = true;
      return { code: 0, stdout: "", stderr: "" };
    }
    throw new Error(`unexpected ${name} ${args.join(" ")}`);
  };
  return m;
}

// A cx whose long sleeps wait for the test.
function context() {
  const sleeps = [];
  const cx = {
    spawn: (fn) => { fn(cx); },
    notify() {},
    sleep: (ms) => new Promise((resolve) => sleeps.push({ ms, resolve })),
  };
  return { cx, sleeps };
}

async function until(check, what) {
  for (let i = 0; i < 200; i++) {
    const v = check();
    if (v) return v;
    await new Promise((r) => setTimeout(r, 5));
  }
  throw new Error(`timed out waiting for ${what}`);
}

function client() {
  const events = [];
  const c = new LspClient((method, params) => events.push({ method, params }));
  return { c, events };
}

test("without Node the client says what is missing; install() connects and asks the daemon to rescan", async () => {
  const m = machine();
  const { cx } = context();
  const { c, events } = client();
  const socket = new Socket();
  websocket.connect = async () => socket;
  c.start(cx);
  await assert.rejects(c.ready(), /not installed/);
  assert.equal(c.missing, "node");
  assert.ok(events.some((e) => e.method === "missing" && e.params.package === "node"));
  await c.install("node");
  assert.deepEqual(m.installs, ["node"]);
  await until(() => events.some((e) => e.method === "connected"), "connected");
  assert.equal(c.missing, null);
  assert.ok(socket.written.some((msg) => msg.method === "rescan"), "the servers waiting for packages start");
  await c.dispose();
});

test("a client waiting for Node looks again later: another copy may have installed it", async () => {
  const m = machine();
  const { cx, sleeps } = context();
  const { c, events } = client();
  websocket.connect = async () => new Socket();
  c.start(cx);
  await assert.rejects(c.ready(), /not installed/);
  const wait = await until(() => sleeps.find((s) => s.ms === 60_000), "the retry pause");
  m.node = true; // another copy installed it
  wait.resolve();
  await until(() => events.some((e) => e.method === "connected"), "connected");
  assert.deepEqual(m.installs, [], "this copy installed nothing");
  await c.dispose();
});

test("dispose while connecting closes the new socket and announces nothing", async () => {
  machine({ node: true });
  const { cx } = context();
  const { c, events } = client();
  const socket = new Socket();
  let open;
  websocket.connect = () => new Promise((resolve) => { open = () => resolve(socket); });
  c.start(cx);
  c.ready().catch(() => {});
  await until(() => open, "the connect");
  await c.dispose();
  open();
  await until(() => socket.closed, "the socket closed");
  assert.ok(!events.some((e) => e.method === "connected"));
  assert.equal(c.socket, null);
});
