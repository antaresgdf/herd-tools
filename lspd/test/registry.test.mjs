import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { findRoot, loadPackages, loadServers, NotInstalledError, resolveCommand, serverForLanguage, SERVERS } from '../src/registry.mjs';
import { tempDir } from './helpers.mjs';

function tree(t, files) {
  const dir = tempDir(t);
  for (const f of files) {
    const p = path.join(dir, f);
    if (f.endsWith('/')) fs.mkdirSync(p, { recursive: true });
    else {
      fs.mkdirSync(path.dirname(p), { recursive: true });
      fs.writeFileSync(p, '');
    }
  }
  return dir;
}

const spec = (language) => serverForLanguage(SERVERS, language);

test('every protocol language maps to its server', () => {
  const expected = {
    go: 'gopls',
    typescript: 'typescript',
    typescriptreact: 'typescript',
    javascript: 'typescript',
    javascriptreact: 'typescript',
    python: 'basedpyright',
    json: 'vscode-json',
    jsonc: 'vscode-json',
    css: 'vscode-css',
    scss: 'vscode-css',
    less: 'vscode-css',
    html: 'vscode-html',
    yaml: 'yaml',
    shellscript: 'bash',
  };
  for (const [language, name] of Object.entries(expected)) assert.equal(spec(language).name, name, language);
  assert.equal(spec('rust'), null);
});

test('gopls roots at the topmost go.work, else the nearest go.mod', (t) => {
  const dir = tree(t, ['go.work', 'svc/go.work', 'svc/mod/go.mod', 'svc/mod/pkg/a.go', 'other/go.mod', 'other/x/b.go', 'loose/c.go']);
  assert.equal(findRoot(spec('go'), path.join(dir, 'svc/mod/pkg/a.go')), dir);
  assert.equal(findRoot(spec('go'), path.join(dir, 'other/x/b.go')), dir, 'the go.work above wins over go.mod');

  const plain = tree(t, ['m/go.mod', 'm/sub/go.mod', 'm/sub/pkg/a.go', 'n/c.go']);
  assert.equal(findRoot(spec('go'), path.join(plain, 'm/sub/pkg/a.go')), path.join(plain, 'm/sub'));
  assert.equal(findRoot(spec('go'), path.join(plain, 'n/c.go')), path.join(plain, 'n'), 'no marker: the file folder');
});

test('typescript and python root at the nearest marker', (t) => {
  const dir = tree(t, ['package.json', 'web/tsconfig.json', 'web/src/deep/a.ts', 'api/pyproject.toml', 'api/app/m.py', 'tools/requirements.txt', 'tools/x.py']);
  assert.equal(findRoot(spec('typescript'), path.join(dir, 'web/src/deep/a.ts')), path.join(dir, 'web'));
  assert.equal(findRoot(spec('javascript'), path.join(dir, 'api/app/m.js')), dir);
  assert.equal(findRoot(spec('python'), path.join(dir, 'api/app/m.py')), path.join(dir, 'api'));
  assert.equal(findRoot(spec('python'), path.join(dir, 'tools/x.py')), path.join(dir, 'tools'));
});

test('json, css, html, yaml and bash root at .git, else the file folder', (t) => {
  const dir = tree(t, ['.git/', 'conf/a/b.yaml', 'conf/a/c.json']);
  assert.equal(findRoot(spec('yaml'), path.join(dir, 'conf/a/b.yaml')), dir);
  assert.equal(findRoot(spec('json'), path.join(dir, 'conf/a/c.json')), dir);
  const worktree = tree(t, ['wt/.git', 'wt/s.sh']);
  assert.equal(findRoot(spec('shellscript'), path.join(worktree, 'wt/s.sh')), path.join(worktree, 'wt'), '.git file of a worktree');
  const bare = tree(t, ['x/y.css']);
  // tempDir lives under the OS temp dir, which has no .git above it.
  assert.equal(findRoot(spec('css'), path.join(bare, 'x/y.css')), path.join(bare, 'x'));
});

test('commands come from installed LSP packages', (t) => {
  const dir = tempDir(t);
  const packages = { typescript: 'typescript-7', 'bash-language-server': 'bash-5', basedpyright: 'basedpyright-1' };
  fs.mkdirSync(path.join(dir, 'typescript-7'));
  const script = path.join(dir, 'bash-5', 'node_modules', 'bash-language-server', 'out', 'cli.js');
  fs.mkdirSync(path.dirname(script), { recursive: true });
  fs.writeFileSync(script, '');
  fs.mkdirSync(path.join(dir, 'bash-5', 'node_modules', '.bin'));
  fs.symlinkSync('../bash-language-server/out/cli.js', path.join(dir, 'bash-5', 'node_modules', '.bin', 'bash-language-server'));

  assert.deepEqual(resolveCommand(spec('typescript'), { dir, packages }), [path.join(dir, 'typescript-7', 'tsc'), '--lsp', '--stdio']);
  assert.deepEqual(resolveCommand(spec('shellscript'), { dir, packages }), [process.execPath, script, 'start']);
  assert.throws(() => resolveCommand(spec('python'), { dir, packages }), (err) => err instanceof NotInstalledError && err.package === 'basedpyright');
  assert.throws(() => resolveCommand(spec('go'), { dir, packages }), /no package gopls/);
  assert.throws(() => resolveCommand(spec('typescript'), { dir: null, packages }), /HERDR_TOOLS_LSP_DIR/);
});

test('loadPackages reads the package folders from release.json', (t) => {
  const root = tempDir(t);
  assert.deepEqual(loadPackages(root), {});
  fs.writeFileSync(path.join(root, 'release.json'), JSON.stringify({ lsp: { packages: { gopls: { id: 'gopls-v0.24.0', file: 'x', sha256: 'y' } } } }));
  assert.deepEqual(loadPackages(root), { gopls: 'gopls-v0.24.0' });
});

test('HERDR_CODE_LSP_SERVERS replaces the table (tests only)', () => {
  assert.equal(loadServers({}), SERVERS);
  const override = [{ name: 'x', languages: ['x'], command: { exec: '/bin/x' }, args: [], root: { kind: 'nearest', markers: [] } }];
  assert.deepEqual(loadServers({ HERDR_CODE_LSP_SERVERS: JSON.stringify(override) }), override);
  assert.throws(() => loadServers({ HERDR_CODE_LSP_SERVERS: '{}' }), /JSON array/);
  assert.throws(() => loadServers({ HERDR_CODE_LSP_SERVERS: '[{"name":"x"}]' }), /bad entry/);
});
