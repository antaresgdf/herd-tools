import assert from 'node:assert/strict';
import { test } from 'node:test';
import { codeActionItem, diagnostics, hover, locations, pathToUri, rangesIntersect, symbols, textEdits, uriToPath, workspaceEdit } from '../src/normalize.mjs';

const r = (line, start = 0, end = 1) => ({ start: { line, character: start }, end: { line, character: end } });

test('URIs and paths convert both ways, with escaping', () => {
  assert.equal(pathToUri('/a b/ü#.ts'), 'file:///a%20b/%C3%BC%23.ts');
  assert.equal(uriToPath('file:///a%20b/%C3%BC%23.ts'), '/a b/ü#.ts');
  assert.equal(uriToPath('untitled:1'), null);
});

test('locations accept Location, Location[], LocationLink[] and null', () => {
  assert.deepEqual(locations(null), []);
  assert.deepEqual(locations({ uri: 'file:///a', range: r(1) }), [{ path: '/a', range: r(1) }]);
  assert.deepEqual(
    locations([
      { targetUri: 'file:///b', targetRange: r(0, 0, 9), targetSelectionRange: r(2, 3, 4), originSelectionRange: r(7) },
      { targetUri: 'jdt://x', targetRange: r(0), targetSelectionRange: r(0) },
    ]),
    [{ path: '/b', range: r(2, 3, 4) }],
  );
});

test('flat SymbolInformation keeps its container and has no children', () => {
  const result = symbols([{ name: 'f', kind: 12, containerName: 'mod', location: { uri: 'file:///m.py', range: r(4) } }], '/m.py');
  assert.deepEqual(result, [{ name: 'f', kind: 12, path: '/m.py', range: r(4), selectionRange: r(4), container: 'mod' }]);
  assert.deepEqual(symbols(null, '/m.py'), []);
});

test('workspaceEdit takes changes when there are no documentChanges', () => {
  assert.deepEqual(workspaceEdit({ changes: { 'file:///a': [{ range: r(0), newText: 'x' }] } }), {
    changes: [{ path: '/a', edits: [{ range: r(0), newText: 'x' }] }],
  });
  assert.deepEqual(workspaceEdit(null), { changes: [] });
  assert.throws(() => workspaceEdit({ documentChanges: [{ kind: 'rename', oldUri: 'file:///a', newUri: 'file:///b' }] }), /resource operation/);
});

test('hover turns every content form into markdown', () => {
  assert.equal(hover(null), null);
  assert.deepEqual(hover({ contents: { kind: 'markdown', value: '*x*' } }), { markdown: '*x*' });
  assert.deepEqual(hover({ contents: { kind: 'plaintext', value: 'a*b' } }), { markdown: 'a\\*b' });
  assert.deepEqual(hover({ contents: 'plain' }), { markdown: 'plain' });
  assert.deepEqual(hover({ contents: [{ language: 'go', value: 'func F()' }, 'doc'] }), {
    markdown: '```go\nfunc F()\n```\n\n---\n\ndoc',
  });
  assert.equal(hover({ contents: [] }), null);
  assert.equal(hover({ contents: { kind: 'markdown', value: '  ' } }), null);
});

test('diagnostics keep range, severity, message, source and code', () => {
  assert.deepEqual(
    diagnostics({ uri: 'file:///a', diagnostics: [{ range: r(1), message: 'm', code: 7, tags: [1], relatedInformation: [] }] }),
    { path: '/a', items: [{ range: r(1), severity: 1, message: 'm', code: 7 }] },
  );
  assert.equal(diagnostics({ uri: 'untitled:1', diagnostics: [] }), null);
});

test('documentChanges keep their order and may repeat a path', () => {
  const doc = (uri, line, newText) => ({ textDocument: { uri, version: 1 }, edits: [{ range: r(line), newText, annotationId: 'a' }] });
  assert.deepEqual(workspaceEdit({ documentChanges: [doc('file:///a', 0, 'x'), doc('file:///b', 1, 'y'), doc('file:///a', 2, 'z')] }), {
    changes: [
      { path: '/a', edits: [{ range: r(0), newText: 'x' }] },
      { path: '/b', edits: [{ range: r(1), newText: 'y' }] },
      { path: '/a', edits: [{ range: r(2), newText: 'z' }] },
    ],
  });
  assert.deepEqual(textEdits(null), []);
});

test('code action items carry title, kind, isPreferred and disabled only', () => {
  assert.deepEqual(codeActionItem(1, { title: 'Run', command: 'x.run', arguments: [] }), { id: 1, title: 'Run' });
  assert.deepEqual(
    codeActionItem(2, { title: 'Fix', kind: 'quickfix', isPreferred: true, edit: {}, data: {}, disabled: { reason: 'no' }, command: { command: 'c' } }),
    { id: 2, title: 'Fix', kind: 'quickfix', isPreferred: true, disabled: { reason: 'no' } },
  );
  assert.deepEqual(codeActionItem(3, { title: 'T', isPreferred: false }), { id: 3, title: 'T' });
});

test('ranges intersect when they share a position', () => {
  const span = (a, b, c, d) => ({ start: { line: a, character: b }, end: { line: c, character: d } });
  assert.equal(rangesIntersect(span(0, 0, 0, 5), span(0, 5, 0, 9)), true, 'touching ends');
  assert.equal(rangesIntersect(span(0, 0, 0, 5), span(0, 6, 0, 9)), false);
  assert.equal(rangesIntersect(span(1, 0, 3, 0), span(2, 4, 2, 4)), true, 'empty range inside');
  assert.equal(rangesIntersect(span(4, 0, 4, 1), span(1, 0, 3, 9)), false);
});
