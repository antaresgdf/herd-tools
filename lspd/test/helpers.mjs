// Shared test helpers: a daemon with the fake server, a WS client, the fake's event log.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as sleep } from 'node:timers/promises';
import WebSocket from 'ws';
import { startDaemon } from '../src/daemon.mjs';
import { silentLogger } from '../src/log.mjs';

export const FAKE_SERVER = fileURLToPath(new URL('./fixtures/fake-server.mjs', import.meta.url));

export function makeTempDir() {
  return fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-lspd-')));
}

export const removeDir = (dir) => fs.rmSync(dir, { recursive: true, force: true });

export function tempDir(t) {
  const dir = makeTempDir();
  t.after(() => removeDir(dir));
  return dir;
}

export function fakeSpec(logFile, flags = []) {
  return {
    name: 'fake',
    languages: ['fake'],
    command: { exec: process.execPath },
    args: [FAKE_SERVER, logFile, ...flags],
    root: { kind: 'nearest', markers: ['.git'] },
  };
}

/** A daemon serving `fake` files with the fake server, closed after the test. */
export async function fakeDaemon(t, { flags, ...options } = {}) {
  const dir = makeTempDir();
  fs.mkdirSync(path.join(dir, '.git'));
  const logFile = path.join(dir, 'fake.log');
  const daemon = await startDaemon({ servers: [fakeSpec(logFile, flags)], log: silentLogger, ...options });
  // The fake server writes its log into `dir` until it exits.
  t.after(async () => {
    await daemon.close();
    removeDir(dir);
  });
  return { daemon, dir, logFile, file: (name) => path.join(dir, name) };
}

export async function waitUntil(check, { timeoutMs = 5000, what = 'condition' } = {}) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const value = await check();
    if (value) return value;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await sleep(20);
  }
}

export function events(logFile) {
  if (!fs.existsSync(logFile)) return [];
  return fs.readFileSync(logFile, 'utf8').trim().split('\n').filter(Boolean).map((l) => JSON.parse(l));
}

export function waitForEvent(logFile, predicate, what = 'fake server event') {
  return waitUntil(() => events(logFile).find(predicate), { what });
}

export class Client {
  static async connect(t, daemon, token = daemon.token) {
    const client = new Client(new WebSocket(`ws://127.0.0.1:${daemon.port}/?token=${token}`));
    await new Promise((resolve, reject) => {
      client.ws.once('open', resolve);
      client.ws.once('error', reject);
    });
    t.after(() => client.close());
    return client;
  }

  constructor(ws) {
    this.ws = ws;
    this.seq = 0;
    this.responses = new Map();
    this.waiting = new Map();
    this.notifications = [];
    ws.on('message', (data) => {
      const message = JSON.parse(data.toString());
      if (message.id === undefined) {
        this.notifications.push(message);
        return;
      }
      const resolve = this.waiting.get(message.id);
      if (resolve) {
        this.waiting.delete(message.id);
        resolve(message);
      } else this.responses.set(message.id, message);
    });
  }

  /** Sends a request; resolves with the whole response message. */
  request(method, params) {
    const id = ++this.seq;
    this.ws.send(JSON.stringify({ id, method, params }));
    return { id, response: new Promise((resolve) => this.waiting.set(id, resolve)) };
  }

  async call(method, params) {
    const message = await this.request(method, params).response;
    if (message.error) throw Object.assign(new Error(message.error.message), { code: message.error.code });
    return message.result;
  }

  notify(method, params) {
    this.ws.send(JSON.stringify({ method, params }));
  }

  waitForNotification(predicate, what = 'notification') {
    return waitUntil(() => this.notifications.find(predicate), { what });
  }

  close() {
    if (this.ws.readyState === WebSocket.OPEN) this.ws.close();
  }

  closed() {
    if (this.ws.readyState === WebSocket.CLOSED) return Promise.resolve();
    return new Promise((resolve) => this.ws.once('close', resolve));
  }
}
