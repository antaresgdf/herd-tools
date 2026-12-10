import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pathToFileURL } from 'node:url';
import WebSocket from 'ws';
import { NotInstalledError, resolveCommand } from '../src/registry.mjs';
import { Client, events, fakeDaemon, waitForEvent, waitUntil } from './helpers.mjs';

const uri = (p) => pathToFileURL(p).href;

test('open returns the server and root; unknown languages get null', async (t) => {
  const { daemon, dir, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  assert.deepEqual(await client.call('open', { path: file('a.fake'), languageId: 'fake', text: 'x' }), { server: 'fake', root: dir });
  assert.equal(await client.call('open', { path: file('a.txt'), languageId: 'plaintext', text: 'x' }), null);
  const bad = await client.request('open', { path: 'relative.fake', languageId: 'fake', text: 'x' }).response;
  assert.equal(bad.error.code, -32602);
});

test('documents are shared across clients with ref counts and daemon-owned versions', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t);
  const a = await Client.connect(t, daemon);
  const b = await Client.connect(t, daemon);
  const p = file('doc.fake');
  await a.call('open', { path: p, languageId: 'fake', text: 'one' });
  await waitForEvent(logFile, (e) => e.event === 'didOpen');
  await b.call('open', { path: p, languageId: 'fake', text: 'one' });
  b.notify('change', { path: p, text: 'two' });
  a.notify('change', { path: p, text: 'three' });
  await waitForEvent(logFile, (e) => e.event === 'didChange' && e.version === 3);

  const opens = events(logFile).filter((e) => e.event === 'didOpen');
  assert.deepEqual(opens.map((e) => [e.uri, e.version, e.text]), [[uri(p), 1, 'one']]);
  const changes = events(logFile).filter((e) => e.event === 'didChange');
  assert.deepEqual(changes.map((e) => [e.version, e.text, e.changes]), [[2, 'two', 1], [3, 'three', 1]]);

  // Opening with other text counts as a change.
  await a.call('open', { path: p, languageId: 'fake', text: 'four' });
  await waitForEvent(logFile, (e) => e.event === 'didChange' && e.version === 4 && e.text === 'four');

  a.notify('save', { path: p, text: 'four' });
  await waitForEvent(logFile, (e) => e.event === 'didSave' && e.text === 'four');

  a.notify('close', { path: p });
  a.notify('close', { path: p });
  b.notify('change', { path: p, text: 'five' });
  await waitForEvent(logFile, (e) => e.event === 'didChange' && e.version === 5);
  assert.equal(events(logFile).filter((e) => e.event === 'didClose').length, 0, 'b still holds the document');

  // A client that disconnects releases its references.
  b.close();
  await waitForEvent(logFile, (e) => e.event === 'didClose' && e.uri === uri(p));

  // Opened again: a new document starting at version 1.
  await a.call('open', { path: p, languageId: 'fake', text: 'again' });
  await waitForEvent(logFile, (e) => e.event === 'didOpen' && e.text === 'again' && e.version === 1);
});

test('initialize advertises the client capabilities and answers server requests', async (t) => {
  const { daemon, dir, logFile, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  await client.call('open', { path: file('a.fake'), languageId: 'fake', text: 'x' });
  const init = await waitForEvent(logFile, (e) => e.event === 'initialize');
  assert.equal(init.rootUri, uri(dir));
  assert.deepEqual(init.workspaceFolders, [{ uri: uri(dir), name: dir.split('/').pop() }]);
  assert.deepEqual(init.capabilities.general.positionEncodings, ['utf-16']);
  assert.equal(init.capabilities.textDocument.documentSymbol.hierarchicalDocumentSymbolSupport, true);
  assert.ok(init.capabilities.textDocument.publishDiagnostics);
  const answers = await waitForEvent(logFile, (e) => e.event === 'serverRequests');
  assert.deepEqual(answers.configuration, [null, null]);
  assert.equal(answers.registered, null);
  assert.equal(answers.progress, null);
  assert.deepEqual(answers.folders, [{ uri: uri(dir), name: dir.split('/').pop() }]);
});

test('results are normalized to paths, Locations, Symbols, edits and markdown', async (t) => {
  const { daemon, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const r = (line, start, end) => ({ start: { line, character: start }, end: { line, character: end } });

  assert.deepEqual(await client.call('definition', { path: p, line: 3, character: 1 }), [{ path: p, range: r(4, 4, 8) }]);
  assert.deepEqual(await client.call('references', { path: p, line: 0, character: 0, includeDeclaration: true }), [
    { path: p, range: r(1, 2, 3) },
    { path: '/fake/other.fake', range: r(5, 0, 4) },
  ]);
  assert.deepEqual(await client.call('hover', { path: p, line: 2, character: 0 }), { markdown: '**hover** 2' });
  assert.deepEqual(await client.call('documentSymbol', { path: p }), [
    {
      name: 'Outer',
      kind: 5,
      detail: 'class',
      path: p,
      range: r(0, 0, 10),
      selectionRange: r(0, 6, 11),
      children: [{ name: 'inner', kind: 6, path: p, range: r(1, 2, 9), selectionRange: r(1, 2, 7) }],
    },
  ]);
  assert.deepEqual(await client.call('workspaceSymbol', { path: p, query: 'Foo' }), [
    { name: 'FooThing', kind: 12, path: '/fake/other.fake', range: r(3, 0, 5), selectionRange: r(3, 0, 5), container: 'pkg' },
  ]);
  assert.deepEqual(await client.call('rename', { path: p, line: 0, character: 0, newName: 'renamed' }), {
    // documentChanges keep their order; a path may come again.
    changes: [
      { path: p, edits: [{ range: r(0, 0, 3), newText: 'renamed' }] },
      { path: '/fake/other.fake', edits: [{ range: r(2, 0, 3), newText: 'renamed' }] },
      { path: p, edits: [{ range: r(4, 0, 3), newText: 'renamed' }] },
    ],
  });
});

test('requests for unknown methods or documents that are not open fail', async (t) => {
  const { daemon, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  assert.equal((await client.request('nope', {}).response).error.code, -32601);
  assert.equal((await client.request('hover', { path: file('x.fake'), line: 0, character: 0 }).response).error.code, -32602);
});

test('a newer request of the same method and file cancels the previous one', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const slow = client.request('hover', { path: p, line: 99, character: 0 });
  await waitForEvent(logFile, (e) => e.event === 'hover' && e.line === 99);
  // Other file or other method: no cancellation.
  const other = file('b.fake');
  await client.call('open', { path: other, languageId: 'fake', text: 'y' });
  assert.deepEqual(await client.call('hover', { path: other, line: 1, character: 0 }), { markdown: '**hover** 1' });
  await client.call('definition', { path: p, line: 1, character: 0 });

  const fast = client.request('hover', { path: p, line: 1, character: 0 });
  const superseded = await slow.response;
  assert.equal(superseded.error.code, -32800);
  assert.deepEqual((await fast.response).result, { markdown: '**hover** 1' });
  await waitForEvent(logFile, (e) => e.event === 'cancelled' && e.line === 99, '$/cancelRequest at the server');
});

test('cancel from the client answers -32800 and cancels at the server', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const slow = client.request('hover', { path: p, line: 99, character: 0 });
  await waitForEvent(logFile, (e) => e.event === 'hover');
  client.notify('cancel', { id: slow.id });
  assert.equal((await slow.response).error.code, -32800);
  await waitForEvent(logFile, (e) => e.event === 'cancelled');
});

test('a request that takes too long fails with RequestFailed', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { requestTimeoutMs: 200 });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const response = await client.request('hover', { path: p, line: 99, character: 0 }).response;
  assert.equal(response.error.code, -32803);
  assert.match(response.error.message, /timed out/);
  await waitForEvent(logFile, (e) => e.event === 'cancelled');
});

test('ContentModified from the server reaches the client with its code', async (t) => {
  const { daemon, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const response = await client.request('hover', { path: p, line: 97, character: 0 }).response;
  assert.deepEqual(response.error, { code: -32801, message: 'content modified' });
});

test('diagnostics go to every client and are replayed to a new one', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t);
  const a = await Client.connect(t, daemon);
  const b = await Client.connect(t, daemon);
  const p = file('a.fake');
  await a.call('open', { path: p, languageId: 'fake', text: 'hello' });
  await waitForEvent(logFile, (e) => e.event === 'didOpen');
  a.notify('change', { path: p, text: 'world' });
  const expected = (version, text) => (m) =>
    m.method === 'diagnostics' && m.params.path === p && m.params.items[0]?.message === `v${version}: ${text}`;
  for (const client of [a, b]) {
    await client.waitForNotification(expected(1, 'hello'));
    await client.waitForNotification(expected(2, 'world'));
  }
  const late = await Client.connect(t, daemon);
  const replayed = await late.waitForNotification((m) => m.method === 'diagnostics');
  assert.deepEqual(replayed.params, {
    path: p,
    items: [{ range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, severity: 2, message: 'v2: world', source: 'fake', code: 'F1' }],
  });
  const status = await late.waitForNotification((m) => m.method === 'status');
  assert.equal(status.params.servers[0].state, 'ready');
});

test('a crashed server restarts and gets its documents again', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { serverTiming: { backoffBaseMs: 50 } });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'first' });
  await waitForEvent(logFile, (e) => e.event === 'didOpen');
  client.notify('change', { path: p, text: 'CRASH' });
  await client.waitForNotification((m) => m.method === 'status' && m.params.servers[0].state === 'restarting');
  // Diagnostics of the dead process are cleared.
  await client.waitForNotification((m) => m.method === 'diagnostics' && m.params.items.length === 0);
  client.notify('change', { path: p, text: 'after' });
  const reopened = await waitForEvent(logFile, (e) => e.event === 'didOpen' && e.text === 'after');
  assert.equal(reopened.version, 3);
  assert.equal(events(logFile).filter((e) => e.event === 'initialize').length, 2);
  assert.deepEqual(await client.call('hover', { path: p, line: 5, character: 0 }), { markdown: '**hover** 5' });
});

test('five crashes in a row make the server failed', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { flags: ['--crash-on-init'], serverTiming: { backoffBaseMs: 10 } });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const failed = await client.waitForNotification((m) => m.method === 'status' && m.params.servers.some((s) => s.state === 'failed'));
  assert.match(failed.params.servers[0].message, /crashed 5 times/);
  assert.equal(events(logFile).filter((e) => e.event === 'initialize').length, 5);
  const response = await client.request('hover', { path: p, line: 0, character: 0 }).response;
  assert.equal(response.error.code, -32803);
  // Closing its last document drops the failed server; the next open starts a new one.
  client.notify('close', { path: p });
  await client.waitForNotification((m) => m.method === 'status' && m.params.servers.some((s) => s.state === 'stopped'));
  assert.equal(daemon.instances.size, 0);
});

test('a server without documents shuts down after its idle time', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { serverTiming: { idleMs: 100 } });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  await waitForEvent(logFile, (e) => e.event === 'didOpen');
  client.notify('close', { path: p });
  await waitForEvent(logFile, (e) => e.event === 'shutdown');
  await waitForEvent(logFile, (e) => e.event === 'exit');
  const stopped = await client.waitForNotification((m) => m.method === 'status' && m.params.servers.some((s) => s.state === 'stopped'));
  assert.equal(stopped.params.servers[0].name, 'fake');
  assert.equal(daemon.instances.size, 0);
});

test('reopening within the idle time keeps the server', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { serverTiming: { idleMs: 300 } });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  client.notify('close', { path: p });
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  await new Promise((resolve) => setTimeout(resolve, 500));
  assert.equal(events(logFile).filter((e) => e.event === 'shutdown').length, 0);
  assert.equal(daemon.instances.size, 1);
});

test('the daemon exits after its idle time without clients', async (t) => {
  let exited = false;
  const { daemon } = await fakeDaemon(t, { idleExitMs: 150, onExit: () => (exited = true) });
  const client = await Client.connect(t, daemon);
  await new Promise((resolve) => setTimeout(resolve, 300));
  assert.equal(exited, false, 'a connected client keeps it alive');
  client.close();
  await waitUntil(() => exited, { what: 'idle exit' });
});

test('connections and HTTP calls without the right token are refused', async (t) => {
  const { daemon } = await fakeDaemon(t);
  const statusCode = await new Promise((resolve, reject) => {
    const ws = new WebSocket(`ws://127.0.0.1:${daemon.port}/?token=wrong`);
    ws.once('unexpected-response', (_req, res) => resolve(res.statusCode));
    ws.once('open', () => reject(new Error('connected with a wrong token')));
  });
  assert.equal(statusCode, 401);
  const noToken = await new Promise((resolve) => {
    const ws = new WebSocket(`ws://127.0.0.1:${daemon.port}/`);
    ws.once('unexpected-response', (_req, res) => resolve(res.statusCode));
  });
  assert.equal(noToken, 401);
  assert.equal((await fetch(`http://127.0.0.1:${daemon.port}/status?token=wrong`)).status, 401);
  const ok = await fetch(`http://127.0.0.1:${daemon.port}/status?token=${daemon.token}`);
  assert.equal(ok.status, 200);
  assert.equal((await ok.json()).pid, process.pid);
});

test('a server that is not installed is reported failed', async (t) => {
  const { daemon, file } = await fakeDaemon(t, {
    resolve: () => {
      throw new Error('not installed: /nowhere/gopls');
    },
  });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const failed = await client.waitForNotification((m) => m.method === 'status' && m.params.servers[0]?.state === 'failed');
  assert.match(failed.params.servers[0].message, /not installed/);
  assert.equal((await client.request('definition', { path: p, line: 0, character: 0 }).response).error.code, -32803);
});

test('a server whose package is missing is reported with it and starts on rescan', async (t) => {
  let installed = false;
  const { daemon, file, logFile } = await fakeDaemon(t, {
    resolve: (spec) => {
      if (!installed) throw new NotInstalledError('fake-pkg');
      return resolveCommand(spec);
    },
  });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'x' });
  const missing = await client.waitForNotification((m) => m.method === 'status' && m.params.servers[0]?.state === 'missing');
  assert.equal(missing.params.servers[0].package, 'fake-pkg');
  assert.equal((await client.request('definition', { path: p, line: 0, character: 0 }).response).error.code, -32803);
  installed = true;
  client.notify('rescan', {});
  await client.waitForNotification((m) => m.method === 'status' && m.params.servers[0]?.state === 'ready');
  const open = await waitForEvent(logFile, (e) => e.event === 'didOpen');
  assert.equal(open.text, 'x');
});

test('changes before the server is ready reach it as the latest text in didOpen', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t);
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'one' });
  client.notify('change', { path: p, text: 'two' });
  const open = await waitForEvent(logFile, (e) => e.event === 'didOpen');
  assert.deepEqual([open.version, open.text], [2, 'two']);
  assert.equal(events(logFile).filter((e) => e.event === 'didChange').length, 0);
});

test('servers with pull diagnostics are pulled after open and change, and cleared on close', async (t) => {
  const { daemon, logFile, file } = await fakeDaemon(t, { flags: ['--pull'], serverTiming: { pullDelayMs: 10 } });
  const client = await Client.connect(t, daemon);
  const p = file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'hello' });
  const message = (text) => (m) => m.method === 'diagnostics' && m.params.path === p && m.params.items[0]?.message === text;
  await client.waitForNotification(message('v1: hello'));
  client.notify('change', { path: p, text: 'world' });
  await client.waitForNotification(message('v2: world'));
  const pulls = events(logFile).filter((e) => e.event === 'pull');
  assert.deepEqual(pulls.map((e) => e.previousResultId), [undefined, '1']);
  client.notify('close', { path: p });
  await client.waitForNotification((m) => m.method === 'diagnostics' && m.params.path === p && m.params.items.length === 0);
});
