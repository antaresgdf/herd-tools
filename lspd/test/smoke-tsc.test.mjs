// Real TypeScript 7 server (the native tsc of the typescript dev dependency); skipped when node_modules is missing.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { startDaemon } from '../src/daemon.mjs';
import { silentLogger } from '../src/log.mjs';
import { LSPD_DIR } from '../src/paths.mjs';
import { SERVERS } from '../src/registry.mjs';
import { Client, makeTempDir, removeDir } from './helpers.mjs';

const tsc = path.join(LSPD_DIR, 'node_modules', '@typescript', `typescript-${process.platform}-${process.arch}`, 'lib', 'tsc');
const installed = fs.existsSync(tsc);
const servers = SERVERS.map((s) => (s.name === 'typescript' ? { ...s, command: { exec: tsc } } : s));

test('tsc --lsp answers definition, references and hover', { skip: !installed && 'node_modules is not installed', timeout: 60_000 }, async (t) => {
  const dir = makeTempDir();
  fs.writeFileSync(path.join(dir, 'tsconfig.json'), JSON.stringify({ compilerOptions: { strict: true }, include: ['*.ts'] }));
  const lib = path.join(dir, 'lib.ts');
  const main = path.join(dir, 'main.ts');
  fs.writeFileSync(lib, 'export function greet(name: string): string {\n  return `hi ${name}`;\n}\n');
  const mainText = "import { greet } from './lib';\n\nconst n: number = greet('x');\n";
  fs.writeFileSync(main, mainText);

  const daemon = await startDaemon({ servers, log: silentLogger });
  t.after(async () => {
    await daemon.close();
    removeDir(dir);
  });
  const client = await Client.connect(t, daemon);
  assert.deepEqual(await client.call('open', { path: main, languageId: 'typescript', text: mainText }), { server: 'typescript', root: dir });

  const position = { path: main, line: 2, character: 19 }; // greet in `greet('x')`
  const definition = await client.call('definition', position);
  assert.deepEqual(definition, [{ path: lib, range: { start: { line: 0, character: 16 }, end: { line: 0, character: 21 } } }]);
  const references = await client.call('references', { ...position, includeDeclaration: true });
  assert.ok(references.some((l) => l.path === lib));
  assert.ok(references.filter((l) => l.path === main).length >= 2);
  const hover = await client.call('hover', position);
  assert.match(hover.markdown, /greet\(name: string\): string/);
  const diag = await client.waitForNotification((m) => m.method === 'diagnostics' && m.params.path === main && m.params.items.length > 0);
  assert.match(diag.params.items[0].message, /not assignable to type 'number'/);
});
