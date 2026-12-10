// The server table of PROTOCOL.md: which server serves a languageId, where
// its project root is and how to start it from its LSP package.
import fs from 'node:fs';
import path from 'node:path';
import { INSTALL_ROOT, lspDir } from './paths.mjs';

const GIT = { kind: 'nearest', markers: ['.git'] };

/**
 * `command` is one of:
 * - `{package, npm: bin}`: `node_modules/.bin/<bin>` of an installed LSP package,
 *   run with the daemon's own node;
 * - `{package, file}`: an executable in an installed LSP package;
 * - `{exec: absolutePath}`: any executable (test override only).
 * Packages are installed on demand (`herdr-tools lsp install <package>`).
 * `root` is `{kind: 'nearest', markers}` or `{kind: 'go'}`.
 */
export const SERVERS = Object.freeze([
  { name: 'gopls', languages: ['go'], command: { package: 'gopls', file: 'gopls' }, args: [], root: { kind: 'go' } },
  {
    name: 'typescript',
    languages: ['typescript', 'typescriptreact', 'javascript', 'javascriptreact'],
    command: { package: 'typescript', file: 'tsc' },
    args: ['--lsp', '--stdio'],
    root: { kind: 'nearest', markers: ['tsconfig.json', 'jsconfig.json', 'package.json'] },
  },
  {
    name: 'basedpyright',
    languages: ['python'],
    command: { package: 'basedpyright', npm: 'basedpyright-langserver' },
    args: ['--stdio'],
    root: {
      kind: 'nearest',
      markers: ['pyproject.toml', 'pyrightconfig.json', 'setup.py', 'setup.cfg', 'requirements.txt'],
    },
  },
  { name: 'vscode-json', languages: ['json', 'jsonc'], command: { package: 'vscode-langservers-extracted', npm: 'vscode-json-language-server' }, args: ['--stdio'], root: GIT },
  { name: 'vscode-css', languages: ['css', 'scss', 'less'], command: { package: 'vscode-langservers-extracted', npm: 'vscode-css-language-server' }, args: ['--stdio'], root: GIT },
  { name: 'vscode-html', languages: ['html'], command: { package: 'vscode-langservers-extracted', npm: 'vscode-html-language-server' }, args: ['--stdio'], root: GIT },
  { name: 'yaml', languages: ['yaml'], command: { package: 'yaml-language-server', npm: 'yaml-language-server' }, args: ['--stdio'], root: GIT },
  { name: 'bash', languages: ['shellscript'], command: { package: 'bash-language-server', npm: 'bash-language-server' }, args: ['start'], root: GIT },
]);

/**
 * The server table. `HERDR_CODE_LSP_SERVERS` replaces it with a JSON array of
 * the same entries; it exists only so tests can run fake servers.
 */
export function loadServers(env = process.env) {
  const override = env.HERDR_CODE_LSP_SERVERS;
  if (!override) return SERVERS;
  const servers = JSON.parse(override);
  if (!Array.isArray(servers)) throw new Error('HERDR_CODE_LSP_SERVERS must be a JSON array');
  for (const s of servers) {
    if (typeof s.name !== 'string' || !Array.isArray(s.languages) || !s.command || !s.root) {
      throw new Error(`HERDR_CODE_LSP_SERVERS: bad entry ${JSON.stringify(s)}`);
    }
  }
  return servers;
}

export function serverForLanguage(servers, languageId) {
  return servers.find((s) => s.languages.includes(languageId)) ?? null;
}

/** A server whose LSP package is not installed yet. */
export class NotInstalledError extends Error {
  constructor(pkg) {
    super(`${pkg} is not installed`);
    this.name = 'NotInstalledError';
    this.package = pkg;
  }
}

/** Package name -> installed folder name, from the release.json of the release at installRoot. */
export function loadPackages(installRoot = INSTALL_ROOT) {
  const file = path.join(installRoot, 'release.json');
  if (!fs.existsSync(file)) return {};
  const release = JSON.parse(fs.readFileSync(file, 'utf8'));
  return Object.fromEntries(Object.entries(release.lsp?.packages ?? {}).map(([name, p]) => [name, p.id]));
}

/**
 * `[file, ...args]` to spawn for a server entry. Throws NotInstalledError when
 * its package is not installed.
 */
export function resolveCommand(server, { dir = lspDir(), packages = loadPackages() } = {}) {
  const { command, args = [] } = server;
  if (command.exec) return [command.exec, ...args];
  const id = packages[command.package];
  if (!id) throw new Error(`server ${server.name}: this herdr-tools release has no package ${command.package}`);
  if (!dir) throw new Error('HERDR_TOOLS_LSP_DIR is not set: start the daemon with herdr-tools lsp ensure');
  const pkg = path.join(dir, id);
  if (!fs.existsSync(pkg)) throw new NotInstalledError(command.package);
  // npm bins are node scripts with `#!/usr/bin/env node`; run them with this
  // node so the user's PATH does not matter.
  if (command.npm) return [process.execPath, fs.realpathSync(path.join(pkg, 'node_modules', '.bin', command.npm)), ...args];
  if (command.file) return [path.join(pkg, command.file), ...args];
  throw new Error(`server ${server.name}: unknown command ${JSON.stringify(command)}`);
}

/** Project root of `filePath` for a server; the file's folder when no marker is found. */
export function findRoot(server, filePath) {
  const dir = path.dirname(filePath);
  const root = server.root.kind === 'go' ? goRoot(dir) : nearest(dir, server.root.markers);
  return root ?? dir;
}

function* ancestors(dir) {
  for (let current = dir; ; current = path.dirname(current)) {
    yield current;
    if (path.dirname(current) === current) return;
  }
}

function nearest(dir, markers) {
  for (const current of ancestors(dir)) {
    if (markers.some((m) => fs.existsSync(path.join(current, m)))) return current;
  }
  return null;
}

/** The topmost `go.work`, else the nearest `go.mod`. */
function goRoot(dir) {
  let work = null;
  for (const current of ancestors(dir)) {
    if (fs.existsSync(path.join(current, 'go.work'))) work = current;
  }
  return work ?? nearest(dir, ['go.mod']);
}
