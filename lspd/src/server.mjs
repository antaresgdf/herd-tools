// One language server process for a (server, root) pair: start, initialize,
// keep documents open in it, restart it after a crash, shut it down when idle.
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline';
import {
  createMessageConnection,
  StreamMessageReader,
  StreamMessageWriter,
  ResponseError,
  ErrorCodes,
  LSPErrorCodes,
} from 'vscode-languageserver-protocol/node';
import { diagnostics as normalizeDiagnostics, pathToUri, workspaceEdit } from './normalize.mjs';
import { DiagnosticPuller } from './pull.mjs';
import { NotInstalledError } from './registry.mjs';

export const DEFAULT_SERVER_TIMING = Object.freeze({
  idleMs: 15 * 60_000,
  backoffBaseMs: 1000,
  backoffMaxMs: 30_000,
  crashWindowMs: 3 * 60_000,
  maxCrashes: 5,
  initializeTimeoutMs: 60_000,
  shutdownTimeoutMs: 3000,
  exitTimeoutMs: 2000,
  pullDelayMs: 200,
});

const SYMBOL_KINDS = Array.from({ length: 26 }, (_, i) => i + 1);

export const CODE_ACTION_KINDS = Object.freeze([
  'quickfix',
  'refactor',
  'refactor.extract',
  'refactor.inline',
  'refactor.rewrite',
  'source',
  'source.organizeImports',
  'source.fixAll',
]);

const APPLY_EDIT_REFUSED = 'herdr-code-lsp applies server edits only while it runs a code action command';

export class LanguageServer {
  /**
   * @param {object} options
   * @param {object} options.spec server table entry
   * @param {string} options.root project root
   * @param {() => string[]} options.resolveCommand `[file, ...args]` to spawn; throws when not installed
   * @param {{onStatus(server): void, onDiagnostics(server, {path, items}): void, onIdle(server): void}} options.hooks
   */
  constructor({ spec, root, resolveCommand, hooks, log, timing = {} }) {
    this.name = spec.name;
    this.root = root;
    this.resolveCommand = resolveCommand;
    this.command = null;
    this.hooks = hooks;
    this.log = log;
    this.timing = { ...DEFAULT_SERVER_TIMING, ...timing };
    this.state = 'starting';
    this.message = undefined;
    /** @type {Map<string, {path: string, uri: string, languageId: string, text: string, version: number}>} */
    this.documents = new Map();
    /** @type {Map<string, object[]>} latest diagnostics per path, in protocol form */
    this.diagnostics = new Map();
    /** @type {Map<string, object[]>} the same diagnostics as the server sent them (for code action context) */
    this.rawDiagnostics = new Map();
    /** edits of `workspace/applyEdit` while a command runs: `{changes, error}`, else null */
    this.editCollector = null;
    /** serializes commands, so each one collects only its own edits */
    this.commandChain = Promise.resolve();
    this.capabilities = {};
    this.crashes = [];
    this.generation = 0;
    this.process = null;
    this.connection = null;
    this.waiters = [];
    /** @type {DiagnosticPuller | null} for servers with pull diagnostics */
    this.puller = null;
    this.idleTimer = null;
    this.restartTimer = null;
  }

  get label() {
    return `${this.name}@${this.root}`;
  }

  status() {
    const s = { name: this.name, root: this.root, state: this.state };
    if (this.message) s.message = this.message;
    if (this.state === 'missing') s.package = this.package;
    return s;
  }

  start() {
    try {
      this.command = this.resolveCommand();
      fs.accessSync(this.command[0], fs.constants.X_OK);
    } catch (err) {
      if (err instanceof NotInstalledError) this.#missing(err.package);
      else this.#fail(`cannot start: ${err.message}`);
      return;
    }
    this.#launch();
  }

  /** Starts a server whose package was missing; the client asks after installing it. */
  retry() {
    if (this.state !== 'missing') return;
    this.#setState('starting');
    this.start();
  }

  /** Resolves when the server is ready; rejects once it has failed or stopped. */
  whenReady() {
    if (this.state === 'ready') return Promise.resolve();
    if (this.state === 'failed' || this.state === 'stopped' || this.state === 'missing') {
      return Promise.reject(new ResponseError(LSPErrorCodes.RequestFailed, `${this.name}: ${this.message ?? this.state}`));
    }
    return new Promise((resolve, reject) => this.waiters.push({ resolve, reject }));
  }

  /**
   * Sends a request once the server is ready. `capability` names the server
   * capability the method needs; without it the request fails with MethodNotFound.
   */
  async request(method, params, token, { capability, what = method } = {}) {
    await this.whenReady();
    if (token.isCancellationRequested) throw new ResponseError(LSPErrorCodes.RequestCancelled, 'cancelled');
    if (capability && !this.capabilities[capability]) {
      throw new ResponseError(ErrorCodes.MethodNotFound, `${this.name} does not support ${what}`);
    }
    return this.connection.sendRequest(method, params, token);
  }

  /**
   * Runs `workspace/executeCommand` and returns the protocol-form changes of
   * every `workspace/applyEdit` the server sends while it runs, in order.
   */
  executeCommand(command, token) {
    const run = this.commandChain.then(async () => {
      const collector = { changes: [], error: null };
      this.editCollector = collector;
      try {
        await this.request('workspace/executeCommand', { command: command.command, arguments: command.arguments }, token, {
          capability: 'executeCommandProvider',
          what: 'commands',
        });
      } catch (err) {
        // A command that fails because an edit was refused reports that refusal.
        if (collector.error) throw new ResponseError(LSPErrorCodes.RequestFailed, collector.error);
        throw err;
      } finally {
        this.editCollector = null;
      }
      if (collector.error) throw new ResponseError(LSPErrorCodes.RequestFailed, collector.error);
      return collector.changes;
    });
    this.commandChain = run.catch(() => {});
    return run;
  }

  /** Diagnostics of an open file as the server sent them. */
  diagnosticsOf(filePath) {
    return this.rawDiagnostics.get(filePath) ?? [];
  }

  openDocument(doc) {
    this.documents.set(doc.path, doc);
    clearTimeout(this.idleTimer);
    this.idleTimer = null;
    if (this.state === 'ready') this.#didOpen(doc);
  }

  changeDocument(doc) {
    if (this.state !== 'ready') return;
    this.#notify('textDocument/didChange', {
      textDocument: { uri: doc.uri, version: doc.version },
      contentChanges: [{ text: doc.text }],
    });
    this.puller?.schedule(doc);
  }

  saveDocument(doc) {
    if (this.state !== 'ready') return;
    const sync = this.capabilities.textDocumentSync;
    const save = typeof sync === 'object' ? sync.save : undefined;
    if (!save) return;
    const params = { textDocument: { uri: doc.uri } };
    if (typeof save === 'object' && save.includeText) params.text = doc.text;
    this.#notify('textDocument/didSave', params);
  }

  closeDocument(doc) {
    this.documents.delete(doc.path);
    if (this.state === 'ready') {
      this.#notify('textDocument/didClose', { textDocument: { uri: doc.uri } });
      this.puller?.forget(doc);
    }
    if (this.documents.size > 0 || this.state === 'stopped') return;
    if (this.state === 'failed' || this.state === 'missing') {
      this.hooks.onIdle(this);
      return;
    }
    this.idleTimer = setTimeout(() => this.hooks.onIdle(this), this.timing.idleMs);
  }

  /** `shutdown` + `exit`; kills the process if it does not leave in time. */
  async stop() {
    if (this.state === 'stopped') return;
    clearTimeout(this.idleTimer);
    clearTimeout(this.restartTimer);
    const wasReady = this.state === 'ready';
    this.#setState('stopped');
    const stopped = new ResponseError(LSPErrorCodes.RequestFailed, `${this.name}: stopped`);
    for (const waiter of this.waiters.splice(0)) waiter.reject(stopped);
    this.#disposePuller();
    const proc = this.process;
    const connection = this.connection;
    this.generation++; // exits of the current process are no longer crashes
    if (proc) {
      const exited = new Promise((resolve) => proc.once('exit', resolve));
      if (wasReady) {
        try {
          await withTimeout(connection.sendRequest('shutdown'), this.timing.shutdownTimeoutMs);
          await connection.sendNotification('exit');
        } catch (err) {
          this.log.warn(`${this.label}: shutdown failed:`, err.message);
        }
      } else {
        proc.kill('SIGTERM');
      }
      const left = await withTimeout(exited, this.timing.exitTimeoutMs).then(() => true, () => false);
      if (!left) proc.kill('SIGKILL');
      connection.dispose();
      this.process = null;
      this.connection = null;
    }
    this.#clearDiagnostics();
    this.log.info(`${this.label}: stopped`);
  }

  #launch() {
    const generation = ++this.generation;
    const [file, ...args] = this.command;
    this.log.info(`${this.label}: starting ${this.command.join(' ')}`);
    const proc = spawn(file, args, { cwd: this.root, stdio: ['pipe', 'pipe', 'pipe'] });
    this.process = proc;
    let exited = false;
    const onExit = (reason) => {
      if (exited) return;
      exited = true;
      if (generation === this.generation) this.#crashed(reason);
    };
    proc.once('error', (err) => onExit(err.message));
    proc.once('exit', (code, signal) => onExit(signal ? `killed by ${signal}` : `exited with code ${code}`));
    proc.stdin.on('error', (err) => this.log.warn(`${this.label}: stdin:`, err.message));
    readline.createInterface({ input: proc.stderr }).on('line', (line) => this.log.info(`${this.label} stderr: ${line}`));

    const connection = createMessageConnection(new StreamMessageReader(proc.stdout), new StreamMessageWriter(proc.stdin), {
      error: (m) => this.log.error(`${this.label} rpc: ${m}`),
      warn: (m) => this.log.warn(`${this.label} rpc: ${m}`),
      info: () => {},
      log: () => {},
    });
    this.connection = connection;
    this.#handleServerMessages(connection);
    connection.listen();
    this.#initialize(connection, generation, proc);
  }

  async #initialize(connection, generation, proc) {
    try {
      const result = await withTimeout(connection.sendRequest('initialize', this.#initializeParams()), this.timing.initializeTimeoutMs);
      if (generation !== this.generation) return;
      this.capabilities = result?.capabilities ?? {};
      if (this.capabilities.diagnosticProvider) {
        this.puller = new DiagnosticPuller({
          connection,
          provider: this.capabilities.diagnosticProvider,
          documents: this.documents,
          publish: (doc, items) => this.#publish({ uri: doc.uri, diagnostics: items }),
          log: this.log,
          label: this.label,
          delayMs: this.timing.pullDelayMs,
        });
      }
      await connection.sendNotification('initialized', {});
      this.#setState('ready');
      for (const doc of this.documents.values()) this.#didOpen(doc);
      for (const waiter of this.waiters.splice(0)) waiter.resolve();
      this.log.info(`${this.label}: ready`);
    } catch (err) {
      if (generation !== this.generation) return;
      this.log.error(`${this.label}: initialize failed:`, err.message);
      proc.kill('SIGKILL');
    }
  }

  #initializeParams() {
    const rootUri = pathToUri(this.root);
    return {
      processId: process.pid,
      clientInfo: { name: 'herdr-code-lsp' },
      rootPath: this.root,
      rootUri,
      workspaceFolders: this.#workspaceFolders(),
      capabilities: {
        general: { positionEncodings: ['utf-16'] },
        window: { workDoneProgress: true },
        workspace: {
          workspaceFolders: true,
          configuration: true,
          symbol: { symbolKind: { valueSet: SYMBOL_KINDS } },
          applyEdit: true,
          executeCommand: {},
          workspaceEdit: { documentChanges: true, resourceOperations: [] },
          diagnostics: { refreshSupport: true },
        },
        textDocument: {
          synchronization: { didSave: true },
          publishDiagnostics: { versionSupport: true },
          hover: { contentFormat: ['markdown', 'plaintext'] },
          definition: { linkSupport: true },
          typeDefinition: { linkSupport: true },
          implementation: { linkSupport: true },
          references: {},
          documentSymbol: { hierarchicalDocumentSymbolSupport: true, symbolKind: { valueSet: SYMBOL_KINDS } },
          rename: { prepareSupport: false },
          formatting: {},
          codeAction: {
            codeActionLiteralSupport: { codeActionKind: { valueSet: CODE_ACTION_KINDS } },
            isPreferredSupport: true,
            disabledSupport: true,
            dataSupport: true,
            resolveSupport: { properties: ['edit'] },
          },
        },
      },
    };
  }

  #workspaceFolders() {
    return [{ uri: pathToUri(this.root), name: path.basename(this.root) }];
  }

  #handleServerMessages(connection) {
    connection.onRequest('workspace/configuration', (params) => params.items.map(() => null));
    connection.onRequest('workspace/workspaceFolders', () => this.#workspaceFolders());
    connection.onRequest('client/registerCapability', () => null);
    connection.onRequest('client/unregisterCapability', () => null);
    connection.onRequest('window/workDoneProgress/create', () => null);
    connection.onRequest('workspace/applyEdit', (params) => this.#applyEdit(params));
    connection.onRequest('workspace/diagnostic/refresh', () => {
      this.puller?.refresh();
      return null;
    });
    connection.onRequest((method) => {
      this.log.warn(`${this.label}: unhandled server request ${method}`);
      return new ResponseError(ErrorCodes.MethodNotFound, `herdr-code-lsp does not handle ${method}`);
    });
    connection.onNotification('textDocument/publishDiagnostics', (params) => this.#publish(params));
    connection.onNotification('window/logMessage', (params) => this.log.info(`${this.label} log: ${params.message}`));
    connection.onNotification('window/showMessage', (params) => this.log.info(`${this.label} message: ${params.message}`));
    connection.onNotification(() => {});
  }

  #didOpen(doc) {
    this.#notify('textDocument/didOpen', {
      textDocument: { uri: doc.uri, languageId: doc.languageId, version: doc.version, text: doc.text },
    });
    this.puller?.schedule(doc);
  }

  /** `publishDiagnostics`-shaped params, pushed or pulled. */
  #publish(params) {
    const diag = normalizeDiagnostics(params);
    if (diag === null) return;
    if (diag.items.length) {
      this.diagnostics.set(diag.path, diag.items);
      this.rawDiagnostics.set(diag.path, params.diagnostics);
    } else {
      this.rawDiagnostics.delete(diag.path);
      if (!this.diagnostics.delete(diag.path)) return;
    }
    this.hooks.onDiagnostics(this, diag);
  }

  #applyEdit({ edit }) {
    const collector = this.editCollector;
    if (!collector) {
      this.log.warn(`${this.label}: refused workspace/applyEdit outside a command`);
      return { applied: false, failureReason: APPLY_EDIT_REFUSED };
    }
    try {
      collector.changes.push(...workspaceEdit(edit).changes);
      return { applied: true };
    } catch (err) {
      collector.error ??= err.message;
      return { applied: false, failureReason: err.message };
    }
  }

  #disposePuller() {
    this.puller?.dispose();
    this.puller = null;
  }

  #notify(method, params) {
    this.connection.sendNotification(method, params).catch((err) => this.log.warn(`${this.label}: ${method} failed:`, err.message));
  }

  #crashed(reason) {
    this.log.warn(`${this.label}: ${reason}`);
    this.#disposePuller();
    this.connection?.dispose();
    this.connection = null;
    this.process = null;
    this.#clearDiagnostics();
    const now = Date.now();
    this.crashes = this.crashes.filter((t) => now - t < this.timing.crashWindowMs);
    this.crashes.push(now);
    if (this.crashes.length >= this.timing.maxCrashes) {
      this.#fail(`crashed ${this.crashes.length} times in ${Math.round(this.timing.crashWindowMs / 1000)} s: ${reason}`);
      return;
    }
    const delay = Math.min(this.timing.backoffMaxMs, this.timing.backoffBaseMs * 2 ** (this.crashes.length - 1));
    this.#setState('restarting', reason);
    this.restartTimer = setTimeout(() => this.#launch(), delay);
  }

  #fail(message) {
    this.log.error(`${this.label}: failed: ${message}`);
    this.#setState('failed', message);
    const error = new ResponseError(LSPErrorCodes.RequestFailed, `${this.name}: ${message}`);
    for (const waiter of this.waiters.splice(0)) waiter.reject(error);
    if (this.documents.size === 0) this.hooks.onIdle(this);
  }

  #missing(pkg) {
    this.log.info(`${this.label}: ${pkg} is not installed`);
    this.package = pkg;
    this.#setState('missing', `${pkg} is not installed`);
    const error = new ResponseError(LSPErrorCodes.RequestFailed, `${this.name}: ${pkg} is not installed`);
    for (const waiter of this.waiters.splice(0)) waiter.reject(error);
    if (this.documents.size === 0) this.hooks.onIdle(this);
  }

  #clearDiagnostics() {
    this.rawDiagnostics.clear();
    for (const filePath of [...this.diagnostics.keys()]) {
      this.diagnostics.delete(filePath);
      this.hooks.onDiagnostics(this, { path: filePath, items: [] });
    }
  }

  #setState(state, message) {
    this.state = state;
    this.message = message;
    this.hooks.onStatus(this);
  }
}

function withTimeout(promise, ms) {
  let timer;
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error(`timed out after ${ms} ms`)), ms);
  });
  return Promise.race([promise, timeout]).finally(() => clearTimeout(timer));
}
