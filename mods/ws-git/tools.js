// Generated from shared/tools.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// Where herdr-tools' CLIs (ws, herdr-agents, herdr-tools, rg) are and how
// to tell they fit these mods. They live in herdr-tools' data folder on each
// machine (install.sh, or herdr-tools install -on MACHINE), and the install
// always links ~/.local/bin/herdr-tools into it. That machine's own shell
// follows the link: neither PATH, XDG_DATA_HOME in the environment Herdr runs
// programs with, nor this computer's home matters.
// No "herdr" import here: env.js runs them, node tests load this file.

// The API the mods are written for: ws/internal/version API. Raise both together.
export const API = 3;

// The exit code for a CLI that is not installed there. The command checks the
// file itself: sh's own code differs (127 in dash and zsh, 126 in macOS's bash 3.2).
export const NOT_FOUND = 127;
// herdr-tools' exit code for an LSP package that is not installed.
export const NOT_INSTALLED = 3;

// The link's target is <data>/current/bin/herdr-tools; the CLIs are beside it.
export const SCRIPT = `l=$(readlink "$HOME/.local/bin/herdr-tools") || exit ${NOT_FOUND}; f="\${l%/*}/$0"; [ -x "$f" ] || exit ${NOT_FOUND}; exec "$f" "$@"`;

/** The exec command and arguments that run CLI `name` with `args`. */
export function toolCommand(name, args) {
  return ["sh", ["-c", SCRIPT, name, ...args]];
}

/** What to do when CLI `name` is not installed on machine `on` (null: this computer). */
export function notInstalledMessage(name, on) {
  return on
    ? `${name} is not installed on ${on}: run herdr-tools install -on ${on} here`
    : `${name} is not installed: run install.sh from a herdr-tools dist folder`;
}

/** Checks a `version` answer against API; returns the problem or null. */
export function apiProblem(name, on, r) {
  if (r.code === NOT_FOUND) return notInstalledMessage(name, on);
  if (r.code !== 0) return `${name} version failed: ${r.stderr.trim() || `exit code ${r.code}`}`;
  let info;
  try {
    info = JSON.parse(r.stdout);
  } catch {
    return `${name} version printed no JSON: install the herdr-tools release these mods came with`;
  }
  if (info.api !== API) {
    return `${name} ${info.version}${on ? ` on ${on}` : ""} offers API ${info.api}, these mods need ${API}: install one herdr-tools release for both`;
  }
  return null;
}
