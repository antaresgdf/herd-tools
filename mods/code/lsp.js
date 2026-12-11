// The mod's side of the language-server daemon (lspd/PROTOCOL.md): one
// WebSocket per mod copy to the daemon of this computer, which runs the
// language servers. herdr-tools lsp ensure starts it on first use; it is
// shared by every copy. The Node runtime it needs and each server are LSP
// packages the person installs on demand (install()).
//
// The connection lives in one long task, started with start(cx) from a
// copy's init: it connects when asked (ready()), reads until the socket
// closes, and reconnects with a growing pause. Nothing is spawned later
// from short-lived tasks, whose children Herdr may not run.
import { checking } from "herdr";
import { WebSocket } from "websocket";
import { tool } from "./env.js";
import { NOT_INSTALLED } from "./tools.js";

// The LSP package of the Node runtime the daemon runs on (herdr-tools lsp ls).
export const NODE_PACKAGE = "node";
// How often a client whose daemon cannot start looks again: another copy may install what is missing.
const MISSING_RETRY_MS = 60_000;

export class LspClient {
  // onEvent(method, params, cx) receives the daemon's diagnostics and status.
  constructor(onEvent) {
    this.onEvent = onEvent;
    this.socket = null;
    this.pending = new Map();
    this.nextId = 1;
    this.docs = new Map(); // path → {languageId, text}: reopened after a reconnect
    this.error = null;
    this.closed = false;
    this.wanted = false;
    this.waiters = [];
    /** @type {((value?: unknown) => void) | null} */
    this.wake = null;
    /** @type {string | null} the LSP package the daemon needs before it can start */
    this.missing = null;
    this.rescanDue = false; // send rescan once connected: a package came while away
  }

  get connected() {
    return Boolean(this.socket);
  }

  // start runs the connection task; call it once, from init.
  start(cx) {
    if (checking()) return;
    cx.spawn(async (cx) => {
      let pause = 1000;
      while (!this.closed) {
        if (!this.wanted) { await new Promise((resolve) => { this.wake = resolve; }); continue; }
        let socket;
        try {
          socket = await this.connect();
        } catch (e) {
          this.error = String(e?.message ?? e);
          for (const w of this.waiters.splice(0)) w.reject(new Error(this.error));
          if (e?.missing) {
            // Wait for install(), or look again in a while: another copy may install it.
            this.missing = e.missing;
            pause = 1000;
            this.onEvent("missing", { package: e.missing }, cx);
            await Promise.race([cx.sleep(MISSING_RETRY_MS), new Promise((resolve) => { this.wake = resolve; })]);
            this.wake = null;
            continue;
          }
          this.onEvent("disconnected", null, cx);
          await cx.sleep(pause);
          pause = Math.min(pause * 2, 30000);
          continue;
        }
        if (this.closed) {
          // dispose() ran while connecting: this socket has no copy left to serve.
          await socket.close().catch(() => {});
          break;
        }
        pause = 1000;
        this.socket = socket;
        this.error = null;
        this.missing = null;
        for (const w of this.waiters.splice(0)) w.resolve();
        for (const [path, doc] of this.docs) this.send({ id: this.nextId++, method: "open", params: { path, ...doc } });
        if (this.rescanDue) {
          // A package was installed while the socket was away: servers waiting for it start now.
          this.rescanDue = false;
          this.notify("rescan", {});
        }
        this.onEvent("connected", null, cx);
        await this.read(socket, cx);
        this.socket = null;
        for (const p of this.pending.values()) p.reject(new Error("language server connection lost"));
        this.pending.clear();
        if (!this.closed) { this.onEvent("disconnected", null, cx); await cx.sleep(pause); }
      }
    });
  }

  // ready resolves once connected, asking the task to connect.
  ready() {
    if (this.socket) return Promise.resolve();
    if (checking() || this.closed) return Promise.reject(new Error("no language servers here"));
    this.wanted = true;
    const p = new Promise((resolve, reject) => this.waiters.push({ resolve, reject }));
    this.wake?.();
    this.wake = null;
    return p;
  }

  async connect() {
    const r = await tool("herdr-tools", ["lsp", "ensure"], { timeout: 20000 });
    if (r.code === NOT_INSTALLED) throw Object.assign(new Error("Language servers are not installed"), { missing: NODE_PACKAGE });
    if (r.code !== 0) throw new Error(lastLine(r.stderr) || "herdr-tools lsp ensure failed");
    const { port, token } = JSON.parse(r.stdout);
    return WebSocket.connect(`ws://127.0.0.1:${port}/?token=${encodeURIComponent(token)}`);
  }

  async read(socket, cx) {
    try {
      for (;;) {
        const data = await socket.read();
        if (typeof data !== "string") continue; // the daemon sends text frames only
        const msg = JSON.parse(data);
        if (msg.id !== undefined && this.pending.has(msg.id)) {
          const p = this.pending.get(msg.id);
          this.pending.delete(msg.id);
          if (msg.error) p.reject(Object.assign(new Error(msg.error.message), { code: msg.error.code }));
          else p.resolve(msg.result);
        } else if (msg.method) {
          this.onEvent(msg.method, msg.params, cx);
        }
      }
    } catch (e) {
      if (!this.closed) this.error = String(e?.message ?? e);
    }
  }

  send(msg) {
    this.socket?.write(JSON.stringify(msg)).catch(() => {});
  }

  // request sends a request and resolves with its result. The previous
  // request of the same method for the same file is cancelled by the daemon.
  request(method, params) {
    if (!this.socket) return Promise.reject(new Error("not connected"));
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.send({ id, method, params });
    });
  }

  notify(method, params) {
    this.send({ method, params });
  }

  // install installs an LSP package (the Node runtime first, when missing),
  // then connects, or has the daemon start the servers that were waiting for it.
  async install(pkg) {
    await installPackage(pkg);
    if (this.socket) {
      this.notify("rescan", {});
      return;
    }
    this.rescanDue = true;
    this.missing = null;
    this.wanted = true;
    this.wake?.();
    this.wake = null;
  }

  async open(path, languageId, text) {
    this.docs.set(path, { languageId, text });
    return this.request("open", { path, languageId, text });
  }

  change(path, text) {
    const doc = this.docs.get(path);
    if (!doc) return;
    doc.text = text;
    this.notify("change", { path, text });
  }

  save(path, text) {
    const doc = this.docs.get(path);
    if (doc) doc.text = text;
    this.notify("save", { path, text });
  }

  closeDoc(path) {
    if (!this.docs.delete(path)) return;
    this.notify("close", { path });
  }

  async dispose() {
    this.closed = true;
    this.wake?.();
    const socket = this.socket;
    this.socket = null;
    if (socket) await socket.close().catch(() => {});
  }
}

// SEVERITY maps LSP diagnostic severities to names.
export const SEVERITY = { 1: "error", 2: "warning", 3: "info", 4: "hint" };

// SYMBOL_KIND names LSP SymbolKind numbers for lists.
export const SYMBOL_KIND = [, "file", "module", "namespace", "package", "class", "method", "property", "field", "constructor",
  "enum", "interface", "function", "variable", "constant", "string", "number", "boolean", "array", "object", "key", "null",
  "enum member", "struct", "event", "operator", "type parameter"];

// installPackage installs one of herdr-tools' packages on this computer: a
// language server (with the Node runtime, when missing) or the diagram renderer.
export async function installPackage(pkg) {
  const r = await tool("herdr-tools", ["lsp", "install", pkg], { timeout: 600_000 });
  if (r.code !== 0) throw new Error(lastLine(r.stderr)?.replace(/^herdr-tools: /, "") || `herdr-tools lsp install exited with code ${r.code}`);
}

function lastLine(text) {
  return text.trim().split("\n").filter(Boolean).at(-1) ?? "";
}
