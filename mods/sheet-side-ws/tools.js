// Generated from shared/tools.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// Where herdr-tools' CLIs (ws, herdr-agents, herdr-tools, rg) are and how
// to tell they fit these mods. They live in herdr-tools' data folder on each
// machine (the mods install them: env.js), and the install always links
// ~/.local/bin/herdr-tools into it. That machine's own shell follows the
// link: neither PATH, XDG_DATA_HOME in the environment Herdr runs programs
// with, nor this computer's home matters.
// No "herdr" import here: env.js runs them, node tests load this file.

// The API the mods are written for: ws/internal/version API. Raise both together.
export const API = 6;

// The exit code for a CLI that is not installed there. The command checks the
// file itself: sh's own code differs (127 in dash and zsh, 126 in macOS's bash 3.2).
export const NOT_FOUND = 127;
// herdr-tools' exit code for an LSP package that is not installed.
export const NOT_INSTALLED = 3;

// The link's target is <data>/current/bin/herdr-tools; the CLIs are beside it.
// ~/.local/bin comes first in their PATH: on a Mac without git of its own the
// install links its git there, before Herdr's login shell has it.
export const SCRIPT = `l=$(readlink "$HOME/.local/bin/herdr-tools") || exit ${NOT_FOUND}; f="\${l%/*}/$0"; [ -x "$f" ] || exit ${NOT_FOUND}; PATH="$HOME/.local/bin:$PATH" exec "$f" "$@"`;

/** The exec command and arguments that run CLI `name` with `args`. */
export function toolCommand(name, args) {
  return ["sh", ["-c", SCRIPT, name, ...args]];
}

/** What is wrong when CLI `name` is not there on machine `on` (null: this computer). */
export function notInstalledMessage(name, on) {
  return `${name} is not installed${on ? ` on ${on}` : ""}: herdr-tools did not install`;
}

/**
 * Checks a `version` answer against API. Returns null when it fits, else
 * {message, install}: install says a herdr-tools install would set it right
 * (the CLI is missing, or offers another API).
 */
export function apiProblem(name, on, r) {
  if (r.code === NOT_FOUND) return { message: notInstalledMessage(name, on), install: true };
  if (r.code !== 0) return { message: `${name} version failed: ${r.stderr.trim() || `exit code ${r.code}`}`, install: false };
  let info;
  try {
    info = JSON.parse(r.stdout);
  } catch {
    return { message: `${name} version printed no JSON`, install: true };
  }
  if (info.api !== API) {
    return { message: `${name} ${info.version}${on ? ` on ${on}` : ""} offers API ${info.api}, these mods need ${API}`, install: true };
  }
  return null;
}

/** The last line a failed run printed, for a short message. */
export function lastLine(r) {
  return (r.stderr || r.stdout || "").trim().split("\n").filter(Boolean).at(-1) ?? `exit code ${r.code}`;
}
