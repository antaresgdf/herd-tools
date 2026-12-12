// The daemon: WebSocket server on 127.0.0.1 for the mod, a few token-checked
// HTTP endpoints for the CLI, and the language servers behind them.
import crypto from 'node:crypto';
import http from 'node:http';
import { WebSocketServer } from 'ws';
import { DocumentStore } from './documents.mjs';
import { findRoot, resolveCommand, serverForLanguage } from './registry.mjs';
import { LanguageServer } from './server.mjs';
import { Session, DEFAULT_REQUEST_TIMEOUT_MS } from './session.mjs';

export const DEFAULT_IDLE_EXIT_MS = 10 * 60_000;

/**
 * Starts the daemon and resolves once it listens.
 * @param {object} options
 * @param {object[]} options.servers server table (registry.mjs)
 * @param {() => void} [options.onExit] called after the daemon closed itself (idle or /shutdown)
 */
export async function startDaemon({
  servers,
  log,
  token = crypto.randomBytes(32).toString('base64url'),
  idleExitMs = DEFAULT_IDLE_EXIT_MS,
  requestTimeoutMs = DEFAULT_REQUEST_TIMEOUT_MS,
  serverTiming = {},
  resolve = resolveCommand,
  onExit = () => {},
}) {
  const documents = new DocumentStore();
  /** @type {Map<string, LanguageServer>} by `name\0root` */
  const instances = new Map();
  /** @type {Map<import('ws').WebSocket, Session>} */
  const sessions = new Map();
  let clientSeq = 0;
  let idleTimer = null;
  let closing = null;

  const send = (socket, message) => {
    if (socket.readyState === socket.OPEN) socket.send(JSON.stringify(message));
  };
  const broadcast = (message) => {
    for (const socket of sessions.keys()) send(socket, message);
  };
  const statusMessage = (extra = []) => ({
    method: 'status',
    params: { servers: [...[...instances.values()].map((s) => s.status()), ...extra] },
  });

  const hooks = {
    onStatus(server) {
      log.info(`status ${server.label}: ${server.state}${server.message ? ` (${server.message})` : ''}`);
      // A stopped server leaves the list; this broadcast is the last one that names it.
      broadcast(statusMessage(instances.has(keyOf(server)) ? [] : [server.status()]));
    },
    onDiagnostics(_server, diag) {
      broadcast({ method: 'diagnostics', params: diag });
    },
    onIdle(server) {
      const key = keyOf(server);
      if (instances.get(key) !== server) return;
      instances.delete(key);
      server.stop().catch((err) => log.error(`${server.label}: stop failed:`, err));
    },
  };

  const daemon = {
    open(clientId, { path: filePath, languageId, text }) {
      const existing = documents.get(filePath);
      if (existing) {
        documents.open(clientId, { path: filePath, languageId, text }, existing.server);
        return { server: existing.server.name, root: existing.server.root };
      }
      const spec = serverForLanguage(servers, languageId);
      if (!spec) return null;
      const root = findRoot(spec, filePath);
      const key = `${spec.name}\0${root}`;
      let server = instances.get(key);
      const created = !server;
      if (created) {
        server = new LanguageServer({ spec, root, resolveCommand: () => resolve(spec), hooks, log, timing: serverTiming });
        instances.set(key, server);
      }
      documents.open(clientId, { path: filePath, languageId, text }, server);
      if (created) server.start();
      return { server: spec.name, root };
    },
    /** Starts the servers whose package was missing: the client installed packages. */
    rescan() {
      for (const server of instances.values()) server.retry();
    },
  };

  const status = () => ({
    pid: process.pid,
    clients: sessions.size,
    servers: [...instances.values()].map((s) => ({ ...s.status(), documents: s.documents.size })),
  });

  const armIdleExit = () => {
    clearTimeout(idleTimer);
    idleTimer = sessions.size === 0 ? setTimeout(() => {
      log.info(`no clients for ${idleExitMs / 1000} s, exiting`);
      close().then(onExit);
    }, idleExitMs) : null;
  };

  const tokenId = crypto.createHash('sha256').update(token).digest('hex').slice(0, 16);
  const tokenOk = (url) => {
    const given = Buffer.from(url.searchParams.get('token') ?? '');
    const expected = Buffer.from(token);
    return given.length === expected.length && crypto.timingSafeEqual(given, expected);
  };

  const httpServer = http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1');
    const reply = (code, body) => {
      res.writeHead(code, { 'content-type': 'application/json' });
      res.end(JSON.stringify(body));
    };
    // Who answers, without the token: its SHA-256 prefix. herdr-tools lsp remote
    // tells which of hc's ssh connections reaches this daemon by it, and sends
    // the token to none that does not.
    if (req.method === 'GET' && url.pathname === '/id') return reply(200, { id: tokenId });
    if (!tokenOk(url)) return reply(401, { error: 'unauthorized' });
    if (req.method === 'GET' && url.pathname === '/health') return reply(200, { pid: process.pid });
    if (req.method === 'GET' && url.pathname === '/status') return reply(200, status());
    if (req.method === 'POST' && url.pathname === '/shutdown') {
      reply(200, { stopping: true });
      log.info('shutdown requested');
      close().then(onExit);
      return;
    }
    reply(404, { error: 'not found' });
  });

  const wss = new WebSocketServer({ noServer: true });
  httpServer.on('upgrade', (req, socket, head) => {
    const url = new URL(req.url, 'http://127.0.0.1');
    if (url.pathname !== '/' || !tokenOk(url) || closing) {
      socket.end('HTTP/1.1 401 Unauthorized\r\nConnection: close\r\nContent-Length: 0\r\n\r\n');
      return;
    }
    wss.handleUpgrade(req, socket, head, (ws) => connected(ws));
  });

  function connected(socket) {
    const id = String(++clientSeq);
    const session = new Session({
      id,
      send: (message) => send(socket, message),
      daemon,
      documents,
      log,
      requestTimeoutMs,
    });
    sessions.set(socket, session);
    armIdleExit();
    log.info(`client ${id} connected (${sessions.size} total)`);
    for (const server of instances.values()) {
      for (const [filePath, items] of server.diagnostics) send(socket, { method: 'diagnostics', params: { path: filePath, items } });
    }
    if (instances.size) send(socket, statusMessage());
    socket.on('message', (data) => session.handle(data.toString()));
    socket.on('error', (err) => log.warn(`client ${id}: ${err.message}`));
    socket.on('close', () => {
      sessions.delete(socket);
      session.dispose();
      log.info(`client ${id} disconnected (${sessions.size} left)`);
      if (!closing) armIdleExit();
    });
  }

  function close() {
    closing ??= (async () => {
      clearTimeout(idleTimer);
      for (const socket of sessions.keys()) socket.close(1001, 'daemon stopping');
      wss.close();
      const stopping = [...instances.values()].map((s) => s.stop());
      instances.clear();
      await Promise.allSettled(stopping);
      await new Promise((resolveClose) => {
        httpServer.close(() => resolveClose());
        httpServer.closeAllConnections();
      });
      log.info('daemon closed');
    })();
    return closing;
  }

  await new Promise((resolveListen, reject) => {
    httpServer.once('error', reject);
    httpServer.listen(0, '127.0.0.1', resolveListen);
  });
  armIdleExit();
  const { port } = httpServer.address();
  log.info(`listening on 127.0.0.1:${port}, pid ${process.pid}`);
  return { port, token, close, status, instances, documents };
}

function keyOf(server) {
  return `${server.name}\0${server.root}`;
}
