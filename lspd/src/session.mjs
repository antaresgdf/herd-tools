// One WebSocket client: decodes its messages, routes them to documents and
// servers and answers with the shapes of PROTOCOL.md.
import path from 'node:path';
import { CancellationTokenSource, ErrorCodes, LSPErrorCodes, ResponseError } from 'vscode-languageserver-protocol/node';
import * as normalize from './normalize.mjs';

export const DEFAULT_REQUEST_TIMEOUT_MS = 15_000;

const CODE_ACTION_TRIGGER_INVOKED = 1;

class ParamsError extends Error {}

/**
 * Client request methods (besides `open`). `prepare(session, params)` checks
 * the params and returns `{path, run(token)}`: `path` keys the auto-cancel of
 * an older request, `run` resolves with the protocol-form result.
 */
const ROUTES = {
  definition: positional('textDocument/definition', normalize.locations),
  typeDefinition: positional('textDocument/typeDefinition', normalize.locations),
  implementation: positional('textDocument/implementation', normalize.locations),
  references: lspRoute({
    lsp: 'textDocument/references',
    params: (doc, p) => ({
      textDocument: { uri: doc.uri },
      position: position(p),
      context: { includeDeclaration: Boolean(p.includeDeclaration) },
    }),
    result: normalize.locations,
  }),
  hover: positional('textDocument/hover', normalize.hover),
  documentSymbol: lspRoute({
    lsp: 'textDocument/documentSymbol',
    params: (doc) => ({ textDocument: { uri: doc.uri } }),
    result: (r, doc) => normalize.symbols(r, doc.path),
  }),
  workspaceSymbol: lspRoute({
    lsp: 'workspace/symbol',
    params: (_doc, p) => ({ query: String(p.query ?? '') }),
    result: (r) => normalize.symbols(r),
  }),
  rename: lspRoute({
    lsp: 'textDocument/rename',
    params: (doc, p) => ({ textDocument: { uri: doc.uri }, position: position(p), newName: string(p, 'newName') }),
    result: normalize.workspaceEdit,
  }),
  formatting: lspRoute({
    lsp: 'textDocument/formatting',
    capability: 'documentFormattingProvider',
    what: 'formatting',
    params: (doc, p) => ({ textDocument: { uri: doc.uri }, options: formattingOptions(p) }),
    result: normalize.textEdits,
  }),
  codeActions: {
    prepare(session, p) {
      const doc = openDocument(session, p);
      const r = range(p.range);
      const only = p.only === undefined ? undefined : stringArray(p, 'only');
      return {
        path: doc.path,
        async run(token) {
          const context = {
            diagnostics: doc.server.diagnosticsOf(doc.path).filter((d) => normalize.rangesIntersect(d.range, r)),
            triggerKind: CODE_ACTION_TRIGGER_INVOKED,
          };
          if (only) context.only = only;
          const actions = await doc.server.request('textDocument/codeAction', { textDocument: { uri: doc.uri }, range: r, context }, token, {
            capability: 'codeActionProvider',
            what: 'code actions',
          });
          if (token.isCancellationRequested) return [];
          return session.keepCodeActions(doc, actions ?? []);
        },
      };
    },
  },
  applyCodeAction: {
    prepare(session, p) {
      const kept = session.codeActions.get(p.id);
      if (!kept) throw new ParamsError(`unknown code action id: ${p.id}`);
      return { path: kept.path, run: (token) => applyCodeAction(kept, token) };
    },
  },
};

function lspRoute({ lsp, params, result, capability, what }) {
  return {
    prepare(session, p) {
      const doc = openDocument(session, p);
      const lspParams = params(doc, p);
      return {
        path: doc.path,
        run: async (token) => result(await doc.server.request(lsp, lspParams, token, { capability, what }), doc),
      };
    },
  };
}

function positional(lsp, result) {
  return lspRoute({ lsp, params: (doc, p) => ({ textDocument: { uri: doc.uri }, position: position(p) }), result });
}

/**
 * Resolves the action when it carries no edit, takes its edit, then runs its
 * command and appends the edits the server applies meanwhile.
 */
async function applyCodeAction({ server, action: kept }, token) {
  if (typeof kept.command === 'string') return { changes: await server.executeCommand(kept, token) };
  if (kept.disabled) throw new ResponseError(LSPErrorCodes.RequestFailed, `code action is disabled: ${kept.disabled.reason}`);
  let action = kept;
  if (!action.edit && server.capabilities.codeActionProvider?.resolveProvider) {
    action = await server.request('codeAction/resolve', action, token);
  }
  const changes = action.edit ? normalize.workspaceEdit(action.edit).changes : [];
  if (action.command) changes.push(...(await server.executeCommand(action.command, token)));
  return { changes };
}

export class Session {
  /**
   * @param {object} options
   * @param {string} options.id client id
   * @param {(message: object) => void} options.send
   * @param {{open(clientId, params): {server, root} | null}} options.daemon
   * @param {import('./documents.mjs').DocumentStore} options.documents
   */
  constructor({ id, send, daemon, documents, log, requestTimeoutMs = DEFAULT_REQUEST_TIMEOUT_MS }) {
    this.id = id;
    this.send = send;
    this.daemon = daemon;
    this.documents = documents;
    this.log = log;
    this.requestTimeoutMs = requestTimeoutMs;
    /** in-flight requests by client request id and by (method, path) */
    this.pending = new Map();
    this.latest = new Map();
    /** @type {Map<number, {server, path: string, action: object}>} actions of the last codeActions call */
    this.codeActions = new Map();
    this.codeActionSeq = 0;
  }

  handle(raw) {
    let message;
    try {
      message = JSON.parse(raw);
    } catch {
      this.log.warn(`client ${this.id}: invalid JSON`);
      return;
    }
    if (message === null || typeof message !== 'object' || typeof message.method !== 'string') {
      this.log.warn(`client ${this.id}: not a message: ${String(raw).slice(0, 200)}`);
      return;
    }
    const params = message.params ?? {};
    if (message.id === undefined) this.#notification(message.method, params);
    else this.#request(message.id, message.method, params);
  }

  /** The client went away: cancel its requests and release its documents. */
  dispose() {
    for (const entry of [...this.pending.values()]) {
      entry.cancellation.cancel();
      this.#settle(entry, null);
    }
    this.codeActions.clear();
    this.documents.releaseClient(this.id);
  }

  /** Replaces the kept code actions with `actions` and returns their protocol items. */
  keepCodeActions(doc, actions) {
    this.codeActions.clear();
    return actions.map((action) => {
      const id = ++this.codeActionSeq;
      this.codeActions.set(id, { server: doc.server, path: doc.path, action });
      return normalize.codeActionItem(id, action);
    });
  }

  #notification(method, params) {
    try {
      switch (method) {
        case 'change':
          this.#known(this.documents.change(filePath(params), text(params)), method, params);
          return;
        case 'save':
          this.#known(this.documents.save(filePath(params), params.text === undefined ? undefined : text(params)), method, params);
          return;
        case 'close':
          this.#known(this.documents.close(this.id, filePath(params)), method, params);
          return;
        case 'cancel':
          this.#cancel(params.id);
          return;
        case 'rescan':
          this.daemon.rescan();
          return;
        default:
          this.log.warn(`client ${this.id}: unknown notification ${method}`);
      }
    } catch (err) {
      this.log.warn(`client ${this.id}: ${method}: ${err.message}`);
    }
  }

  #known(found, method, params) {
    if (!found) this.log.info(`client ${this.id}: ${method} for a document that is not open: ${params.path}`);
  }

  #request(id, method, params) {
    if (method === 'open') {
      this.#reply(id, () => {
        if (typeof params.languageId !== 'string') throw new ParamsError('languageId must be a string');
        return this.daemon.open(this.id, { path: filePath(params), languageId: params.languageId, text: text(params) });
      });
      return;
    }
    const route = ROUTES[method];
    if (!route) {
      this.send({ id, error: { code: ErrorCodes.MethodNotFound, message: `unknown method ${method}` } });
      return;
    }
    let prepared;
    try {
      prepared = route.prepare(this, params);
    } catch (err) {
      this.send({ id, error: errorOf(err) });
      return;
    }

    const key = `${method}\0${prepared.path}`;
    const previous = this.latest.get(key);
    if (previous) {
      previous.cancellation.cancel();
      this.#settle(previous, { error: { code: LSPErrorCodes.RequestCancelled, message: 'superseded by a newer request' } });
    }
    const entry = { id, key, cancellation: new CancellationTokenSource(), timer: null, settled: false };
    entry.timer = setTimeout(() => {
      entry.cancellation.cancel();
      this.#settle(entry, {
        error: { code: LSPErrorCodes.RequestFailed, message: `${method} timed out after ${this.requestTimeoutMs / 1000} s` },
      });
    }, this.requestTimeoutMs);
    this.pending.set(id, entry);
    this.latest.set(key, entry);

    prepared.run(entry.cancellation.token).then(
      (result) => this.#settle(entry, { result }),
      (err) => this.#settle(entry, { error: errorOf(err) }),
    );
  }

  #cancel(id) {
    const entry = this.pending.get(id);
    if (!entry) return;
    entry.cancellation.cancel();
    this.#settle(entry, { error: { code: LSPErrorCodes.RequestCancelled, message: 'cancelled' } });
  }

  /** Answers a request once; `reply` null settles it silently. */
  #settle(entry, reply) {
    if (entry.settled) return;
    entry.settled = true;
    clearTimeout(entry.timer);
    entry.cancellation.dispose();
    this.pending.delete(entry.id);
    if (this.latest.get(entry.key) === entry) this.latest.delete(entry.key);
    if (reply) this.send({ id: entry.id, ...reply });
  }

  #reply(id, compute) {
    try {
      this.send({ id, result: compute() });
    } catch (err) {
      this.send({ id, error: errorOf(err) });
    }
  }
}

function openDocument(session, params) {
  const doc = session.documents.get(filePath(params));
  if (!doc) throw new ParamsError(`document is not open: ${params.path}`);
  return doc;
}

function filePath(params) {
  if (typeof params.path !== 'string' || !path.isAbsolute(params.path)) {
    throw new ParamsError(`path must be absolute: ${params.path}`);
  }
  return path.normalize(params.path);
}

function text(params) {
  return string(params, 'text');
}

function string(params, name) {
  if (typeof params[name] !== 'string') throw new ParamsError(`${name} must be a string`);
  return params[name];
}

function stringArray(params, name) {
  const value = params[name];
  if (!Array.isArray(value) || !value.every((v) => typeof v === 'string')) throw new ParamsError(`${name} must be an array of strings`);
  return value;
}

function position(p) {
  if (!Number.isInteger(p?.line) || !Number.isInteger(p?.character) || p.line < 0 || p.character < 0) {
    throw new ParamsError('line and character must be non-negative integers');
  }
  return { line: p.line, character: p.character };
}

function range(r) {
  return { start: position(r?.start), end: position(r?.end) };
}

function formattingOptions(p) {
  if (!Number.isInteger(p.tabSize) || p.tabSize < 1) throw new ParamsError('tabSize must be a positive integer');
  if (typeof p.insertSpaces !== 'boolean') throw new ParamsError('insertSpaces must be a boolean');
  return { tabSize: p.tabSize, insertSpaces: p.insertSpaces };
}

// Codes from -32099 to -32000 are JSON-RPC implementation errors of the
// connection to the server (write failed, connection closed), not answers of it.
const isConnectionError = (code) => code >= -32099 && code <= -32000;

function errorOf(err) {
  if (err instanceof ParamsError) return { code: ErrorCodes.InvalidParams, message: err.message };
  if (err instanceof ResponseError && !isConnectionError(err.code)) return { code: err.code, message: err.message };
  return { code: LSPErrorCodes.RequestFailed, message: err.message };
}
