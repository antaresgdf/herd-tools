// Where the daemon keeps its state and where its language servers are installed.
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

/** The lspd directory: `<release>/lspd`. */
export const LSPD_DIR = path.dirname(path.dirname(fileURLToPath(import.meta.url)));

/** The herdr-tools release the daemon runs from: its release.json names the LSP packages. */
export const INSTALL_ROOT = path.dirname(LSPD_DIR);

/**
 * Where herdr-tools installs LSP packages. `herdr-tools lsp ensure` starts the
 * daemon with HERDR_TOOLS_LSP_DIR set; without it no package can be found.
 */
export function lspDir(env = process.env) {
  return env.HERDR_TOOLS_LSP_DIR || null;
}

export const CLI_PATH = path.join(LSPD_DIR, 'src', 'cli.mjs');

export function stateDir(env = process.env) {
  const base = env.XDG_STATE_HOME || path.join(os.homedir(), '.local', 'state');
  return path.join(base, 'herdr-tools');
}

/**
 * The daemon's files. herdr-tools names them after the release
 * (HERDR_TOOLS_LSPD_NAME=lspd-<version>): on a machine other computers use
 * with other releases, each release keeps its own daemon.
 */
export function statePaths(env = process.env) {
  const dir = stateDir(env);
  const name = env.HERDR_TOOLS_LSPD_NAME || 'lspd';
  return {
    dir,
    state: path.join(dir, `${name}.json`),
    lock: path.join(dir, `${name}.lock`),
    log: path.join(dir, `${name}.log`),
  };
}
