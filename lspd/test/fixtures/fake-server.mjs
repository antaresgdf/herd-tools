// A tiny LSP server over stdio for the tests. It appends what it receives to
// the event log given as the first argument (one JSON object per line).
//
// Behaviour switches:
// - `--crash-on-init`: exit at `initialize`;
// - `--pull`: diagnostics only through `textDocument/diagnostic`, none pushed;
// - `--no-format`: no documentFormattingProvider;
// - didSave: sends a `workspace/applyEdit` outside any command;
// - commands `fake.apply` (two applyEdits) and `fake.bad` (an applyEdit that creates a file).
// - didChange with text `CRASH`: exit with code 1;
// - hover at line 99: never answers until cancelled;
// - hover at line 97: answers ContentModified.
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import {
  createMessageConnection,
  StreamMessageReader,
  StreamMessageWriter,
  ResponseError,
  LSPErrorCodes,
} from 'vscode-languageserver-protocol/node';

const [logFile, ...flags] = process.argv.slice(2);
const record = (event, data = {}) => fs.appendFileSync(logFile, `${JSON.stringify({ event, pid: process.pid, ...data })}\n`);

const conn = createMessageConnection(new StreamMessageReader(process.stdin), new StreamMessageWriter(process.stdout));
const otherUri = 'file:///fake/other.fake';
const range = (line, start, end) => ({ start: { line, character: start }, end: { line, character: end } });
const pull = flags.includes('--pull');
/** uri → {version, text} */
const docs = new Map();

conn.onRequest('initialize', (params) => {
  record('initialize', { rootUri: params.rootUri, capabilities: params.capabilities, workspaceFolders: params.workspaceFolders });
  if (flags.includes('--crash-on-init')) process.exit(3);
  return {
    capabilities: {
      textDocumentSync: { openClose: true, change: 1, save: { includeText: true } },
      definitionProvider: true,
      referencesProvider: true,
      hoverProvider: true,
      documentSymbolProvider: true,
      workspaceSymbolProvider: true,
      renameProvider: true,
      ...(flags.includes('--no-format') ? {} : { documentFormattingProvider: true }),
      codeActionProvider: { resolveProvider: true, codeActionKinds: ['quickfix', 'refactor.extract', 'refactor.inline', 'source'] },
      executeCommandProvider: { commands: ['fake.apply', 'fake.bad'] },
      ...(pull ? { diagnosticProvider: { interFileDependencies: false, workspaceDiagnostics: false } } : {}),
    },
  };
});

conn.onNotification('initialized', async () => {
  record('initialized');
  const configuration = await conn.sendRequest('workspace/configuration', { items: [{ section: 'a' }, { section: 'b' }] });
  const registered = await conn.sendRequest('client/registerCapability', { registrations: [] });
  const progress = await conn.sendRequest('window/workDoneProgress/create', { token: 't' });
  const folders = await conn.sendRequest('workspace/workspaceFolders');
  record('serverRequests', { configuration, registered, progress, folders });
});

const diagnosticsOf = (version, text) => [
  { range: range(0, 0, 1), severity: 2, source: 'fake', code: 'F1', message: `v${version}: ${text.split('\n')[0]}`, data: { fix: version } },
];
const publish = (uri, version, text) => {
  docs.set(uri, { version, text });
  if (!pull) conn.sendNotification('textDocument/publishDiagnostics', { uri, version, diagnostics: diagnosticsOf(version, text) });
};

conn.onRequest('textDocument/diagnostic', ({ textDocument, previousResultId }) => {
  const doc = docs.get(textDocument.uri);
  record('pull', { uri: textDocument.uri, previousResultId });
  const resultId = String(doc.version);
  if (previousResultId === resultId) return { kind: 'unchanged', resultId };
  return { kind: 'full', resultId, items: diagnosticsOf(doc.version, doc.text) };
});

conn.onNotification('textDocument/didOpen', ({ textDocument: d }) => {
  record('didOpen', { uri: d.uri, version: d.version, text: d.text, languageId: d.languageId });
  publish(d.uri, d.version, d.text);
});
conn.onNotification('textDocument/didChange', ({ textDocument: d, contentChanges }) => {
  const text = contentChanges[0].text;
  record('didChange', { uri: d.uri, version: d.version, text, changes: contentChanges.length });
  if (text === 'CRASH') process.exit(1);
  publish(d.uri, d.version, text);
});
conn.onNotification('textDocument/didSave', async ({ textDocument: d, text }) => {
  record('didSave', { uri: d.uri, text });
  const answer = await conn.sendRequest('workspace/applyEdit', { edit: { changes: { [d.uri]: [{ range: range(0, 0, 0), newText: 'x' }] } } });
  record('applyEditOutside', { answer });
});
conn.onNotification('textDocument/didClose', ({ textDocument: d }) => record('didClose', { uri: d.uri }));

conn.onRequest('textDocument/definition', ({ textDocument, position }) => [
  {
    targetUri: textDocument.uri,
    targetRange: range(position.line + 1, 0, 20),
    targetSelectionRange: range(position.line + 1, 4, 8),
  },
  { targetUri: 'untitled:Untitled-1', targetRange: range(0, 0, 1), targetSelectionRange: range(0, 0, 1) },
]);

conn.onRequest('textDocument/references', ({ textDocument, context }) => [
  { uri: textDocument.uri, range: range(1, 2, 3) },
  ...(context.includeDeclaration ? [{ uri: otherUri, range: range(5, 0, 4) }] : []),
]);

conn.onRequest('textDocument/hover', ({ position }, token) => {
  record('hover', { line: position.line });
  if (position.line === 97) throw new ResponseError(LSPErrorCodes.ContentModified, 'content modified');
  if (position.line === 99) {
    return new Promise((resolve) => {
      token.onCancellationRequested(() => {
        record('cancelled', { line: position.line });
        resolve(new ResponseError(LSPErrorCodes.RequestCancelled, 'cancelled'));
      });
    });
  }
  return { contents: { kind: 'markdown', value: `**hover** ${position.line}` } };
});

conn.onRequest('textDocument/documentSymbol', () => [
  {
    name: 'Outer',
    kind: 5,
    detail: 'class',
    range: range(0, 0, 10),
    selectionRange: range(0, 6, 11),
    children: [{ name: 'inner', kind: 6, range: range(1, 2, 9), selectionRange: range(1, 2, 7) }],
  },
]);

conn.onRequest('workspace/symbol', ({ query }) => [
  { name: `${query}Thing`, kind: 12, containerName: 'pkg', location: { uri: otherUri, range: range(3, 0, 5) } },
]);

conn.onRequest('textDocument/rename', ({ textDocument, newName }) => ({
  documentChanges: [
    { textDocument: { uri: textDocument.uri, version: 1 }, edits: [{ range: range(0, 0, 3), newText: newName }] },
    { textDocument: { uri: otherUri, version: null }, edits: [{ range: range(2, 0, 3), newText: newName, annotationId: 'x' }] },
    { textDocument: { uri: textDocument.uri, version: 1 }, edits: [{ range: range(4, 0, 3), newText: newName }] },
  ],
}));

conn.onRequest('textDocument/formatting', ({ textDocument, options }) => {
  record('formatting', { uri: textDocument.uri, options });
  return [{ range: range(0, 0, 3), newText: `tab=${options.tabSize} spaces=${options.insertSpaces}` }];
});

const edit = (uri, line, newText) => ({ changes: { [uri]: [{ range: range(line, 0, 1), newText }] } });

conn.onRequest('textDocument/codeAction', ({ textDocument, range: r, context }) => {
  record('codeAction', { range: r, context });
  const uri = textDocument.uri;
  const actions = [
    { title: 'Fix with edit', kind: 'quickfix', isPreferred: true, diagnostics: context.diagnostics, edit: edit(uri, 0, 'fixed') },
    { title: 'Extract (resolve)', kind: 'refactor.extract', data: { uri } },
    { title: 'Edit then command', kind: 'source', edit: edit(uri, 1, 'first'), command: { title: 'c', command: 'fake.apply', arguments: [uri] } },
    { title: 'Run command', command: 'fake.apply', arguments: [uri] },
    { title: 'Disabled', kind: 'refactor.inline', disabled: { reason: 'not here' } },
    { title: 'Bad command', command: 'fake.bad', arguments: [uri] },
  ];
  if (!context.only) return actions;
  return actions.filter((a) => a.kind && context.only.some((k) => a.kind === k || a.kind.startsWith(`${k}.`)));
});

conn.onRequest('codeAction/resolve', (action) => {
  record('resolve', { title: action.title, data: action.data });
  return { ...action, edit: edit(action.data.uri, 7, 'extracted') };
});

conn.onRequest('workspace/executeCommand', async ({ command, arguments: args }) => {
  record('executeCommand', { command, args });
  const [uri] = args;
  const edits =
    command === 'fake.apply'
      ? [edit(uri, 2, 'from command 1'), { documentChanges: [{ textDocument: { uri, version: null }, edits: [{ range: range(3, 0, 1), newText: 'from command 2' }] }] }]
      : [{ documentChanges: [{ kind: 'create', uri: 'file:///fake/new.fake' }] }];
  for (const e of edits) {
    const answer = await conn.sendRequest('workspace/applyEdit', { edit: e });
    record('applyEditAnswer', { command, answer });
    // Like gopls: a refused edit fails the command with an error of its own.
    if (!answer.applied) throw new ResponseError(0, `edits not applied: ${answer.failureReason}`);
  }
  return null;
});

conn.onRequest('shutdown', () => {
  record('shutdown');
  return null;
});
conn.onNotification('exit', () => {
  record('exit');
  process.exit(0);
});

record('started', { cwd: process.cwd(), self: fileURLToPath(import.meta.url) });
conn.listen();
