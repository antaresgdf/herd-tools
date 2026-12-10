// formatting, codeActions and applyCodeAction against the fake server.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pathToFileURL } from 'node:url';
import { Client, events, fakeDaemon, waitForEvent } from './helpers.mjs';

const r = (line, start, end) => ({ start: { line, character: start }, end: { line, character: end } });

/** A daemon with one open, initialized file whose diagnostics have arrived. */
async function opened(t, options) {
  const ctx = await fakeDaemon(t, options);
  const client = await Client.connect(t, ctx.daemon);
  const p = ctx.file('a.fake');
  await client.call('open', { path: p, languageId: 'fake', text: 'hello' });
  await client.waitForNotification((m) => m.method === 'diagnostics' && m.params.path === p);
  return { ...ctx, client, p };
}

test('initialize advertises code actions, applyEdit and formatting', async (t) => {
  const { logFile } = await opened(t);
  const { capabilities } = await waitForEvent(logFile, (e) => e.event === 'initialize');
  assert.equal(capabilities.workspace.applyEdit, true);
  assert.deepEqual(capabilities.workspace.workspaceEdit, { documentChanges: true, resourceOperations: [] });
  assert.deepEqual(capabilities.textDocument.formatting, {});
  const codeAction = capabilities.textDocument.codeAction;
  for (const kind of ['quickfix', 'refactor', 'refactor.extract', 'refactor.inline', 'refactor.rewrite', 'source', 'source.organizeImports']) {
    assert.ok(codeAction.codeActionLiteralSupport.codeActionKind.valueSet.includes(kind), kind);
  }
  assert.equal(codeAction.isPreferredSupport, true);
  assert.equal(codeAction.disabledSupport, true);
  assert.equal(codeAction.dataSupport, true);
  assert.deepEqual(codeAction.resolveSupport, { properties: ['edit'] });
});

test('formatting sends the options and returns plain text edits', async (t) => {
  const { client, p, logFile } = await opened(t);
  assert.deepEqual(await client.call('formatting', { path: p, tabSize: 4, insertSpaces: false }), [
    { range: r(0, 0, 3), newText: 'tab=4 spaces=false' },
  ]);
  const sent = await waitForEvent(logFile, (e) => e.event === 'formatting');
  assert.deepEqual(sent.options, { tabSize: 4, insertSpaces: false });
  const bad = await client.request('formatting', { path: p, tabSize: 0, insertSpaces: true }).response;
  assert.equal(bad.error.code, -32602);
});

test('formatting on a server without documentFormattingProvider is MethodNotFound', async (t) => {
  const { client, p } = await opened(t, { flags: ['--no-format'] });
  const response = await client.request('formatting', { path: p, tabSize: 2, insertSpaces: true }).response;
  assert.equal(response.error.code, -32601);
  assert.equal(response.error.message, 'fake does not support formatting');
});

test('codeActions sends intersecting diagnostics as the server sent them, and only', async (t) => {
  const { client, p, logFile } = await opened(t);
  const items = await client.call('codeActions', { path: p, range: r(0, 1, 1) });
  assert.deepEqual(
    items.map(({ id, ...rest }) => (assert.equal(typeof id, 'number'), rest)),
    [
      { title: 'Fix with edit', kind: 'quickfix', isPreferred: true },
      { title: 'Extract (resolve)', kind: 'refactor.extract' },
      { title: 'Edit then command', kind: 'source' },
      { title: 'Run command' },
      { title: 'Disabled', kind: 'refactor.inline', disabled: { reason: 'not here' } },
      { title: 'Bad command' },
    ],
  );
  const [first] = events(logFile).filter((e) => e.event === 'codeAction');
  assert.deepEqual(first.range, r(0, 1, 1));
  assert.equal(first.context.only, undefined);
  assert.equal(first.context.triggerKind, 1);
  assert.equal(first.context.diagnostics.length, 1);
  assert.deepEqual(first.context.diagnostics[0].data, { fix: 1 }, 'raw diagnostic fields such as data are kept');

  const refactors = await client.call('codeActions', { path: p, range: r(3, 0, 4), only: ['refactor'] });
  assert.deepEqual(refactors.map((a) => a.title), ['Extract (resolve)', 'Disabled']);
  const second = events(logFile).filter((e) => e.event === 'codeAction')[1];
  assert.deepEqual(second.context.only, ['refactor']);
  assert.deepEqual(second.context.diagnostics, [], 'diagnostics outside the range are left out');

  const bad = await client.request('codeActions', { path: p, range: r(0, 0, 0), only: 'refactor' }).response;
  assert.equal(bad.error.code, -32602);
});

test('applyCodeAction returns the edit of an action', async (t) => {
  const { client, p } = await opened(t);
  const actions = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  const fix = actions.find((a) => a.title === 'Fix with edit');
  assert.deepEqual(await client.call('applyCodeAction', { id: fix.id }), { changes: [{ path: p, edits: [{ range: r(0, 0, 1), newText: 'fixed' }] }] });
});

test('applyCodeAction resolves an action without an edit', async (t) => {
  const { client, p, dir, logFile } = await opened(t);
  const actions = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  const extract = actions.find((a) => a.title === 'Extract (resolve)');
  assert.deepEqual(await client.call('applyCodeAction', { id: extract.id }), {
    changes: [{ path: p, edits: [{ range: r(7, 0, 1), newText: 'extracted' }] }],
  });
  const resolved = await waitForEvent(logFile, (e) => e.event === 'resolve');
  assert.deepEqual(resolved.data, { uri: pathToFileURL(`${dir}/a.fake`).href }, 'data goes back to the server');
});

test('applyCodeAction runs the command and collects its applyEdits after the edit', async (t) => {
  const { client, p, logFile } = await opened(t);
  const actions = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  const both = actions.find((a) => a.title === 'Edit then command');
  assert.deepEqual(await client.call('applyCodeAction', { id: both.id }), {
    changes: [
      { path: p, edits: [{ range: r(1, 0, 1), newText: 'first' }] },
      { path: p, edits: [{ range: r(2, 0, 1), newText: 'from command 1' }] },
      { path: p, edits: [{ range: r(3, 0, 1), newText: 'from command 2' }] },
    ],
  });
  const answers = events(logFile).filter((e) => e.event === 'applyEditAnswer').map((e) => e.answer);
  assert.deepEqual(answers, [{ applied: true }, { applied: true }]);

  const bare = actions.find((a) => a.title === 'Run command');
  const result = await client.call('applyCodeAction', { id: bare.id });
  assert.deepEqual(result.changes.map((c) => c.edits[0].newText), ['from command 1', 'from command 2']);
  const commands = events(logFile).filter((e) => e.event === 'executeCommand');
  assert.deepEqual(commands.map((e) => e.command), ['fake.apply', 'fake.apply']);
});

test('an applyEdit that needs a resource operation fails the action', async (t) => {
  const { client, p, logFile } = await opened(t);
  const actions = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  const bad = actions.find((a) => a.title === 'Bad command');
  const response = await client.request('applyCodeAction', { id: bad.id }).response;
  assert.equal(response.error.code, -32803);
  assert.match(response.error.message, /resource operation: create/);
  const answer = await waitForEvent(logFile, (e) => e.event === 'applyEditAnswer' && e.command === 'fake.bad');
  assert.equal(answer.answer.applied, false);
});

test('disabled actions, unknown ids and replaced sets are refused', async (t) => {
  const { client, p, daemon } = await opened(t);
  const first = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  const disabled = first.find((a) => a.title === 'Disabled');
  const response = await client.request('applyCodeAction', { id: disabled.id }).response;
  assert.equal(response.error.code, -32803);
  assert.match(response.error.message, /not here/);
  assert.equal((await client.request('applyCodeAction', { id: 12345 }).response).error.code, -32602);

  // A new codeActions call replaces the client's set.
  const second = await client.call('codeActions', { path: p, range: r(0, 0, 0) });
  assert.equal((await client.request('applyCodeAction', { id: first[0].id }).response).error.code, -32602);
  assert.ok((await client.call('applyCodeAction', { id: second[0].id })).changes.length);

  // Sets are per client.
  const other = await Client.connect(t, daemon);
  assert.equal((await other.request('applyCodeAction', { id: second[0].id }).response).error.code, -32602);
});

test('an applyEdit outside applyCodeAction is refused', async (t) => {
  const { client, p, logFile } = await opened(t);
  client.notify('save', { path: p, text: 'hello' });
  const { answer } = await waitForEvent(logFile, (e) => e.event === 'applyEditOutside');
  assert.equal(answer.applied, false);
  assert.match(answer.failureReason, /only while it runs a code action command/);
});

test('commands of two clients at once each collect only their own edits', async (t) => {
  const { client, p, daemon } = await opened(t);
  const other = await Client.connect(t, daemon);
  await other.call('open', { path: p, languageId: 'fake', text: 'hello' });
  const mine = (await client.call('codeActions', { path: p, range: r(0, 0, 0) })).find((a) => a.title === 'Run command');
  const theirs = (await other.call('codeActions', { path: p, range: r(0, 0, 0) })).find((a) => a.title === 'Run command');
  const [a, b] = await Promise.all([client.call('applyCodeAction', { id: mine.id }), other.call('applyCodeAction', { id: theirs.id })]);
  for (const result of [a, b]) assert.deepEqual(result.changes.map((c) => c.edits[0].newText), ['from command 1', 'from command 2']);
});
