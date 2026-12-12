// Running the ws CLI from the mod: every screen goes through these.
import { tool } from "./env.js";
import { openUnlock } from "./unlock.js";

/**
 * `on`: the machine dir is on, null for this computer. `again`: the Repos panel's
 * run, which it repeats when the run waited for a locked SSH key and the person unlocked it.
 * @typedef {{ on: string | null, timeout?: number, again?: { dir: string, op: string } }} WsOptions
 */

// A ws run without a timeout of its own: exec's 30 s default is short for
// another machine, where every run is a round trip through herdr-core.
export const RUN_TIMEOUT = 60_000;

// Runs ws in dir on machine `on`. Rejects when ws is not installed there,
// offers another API, or the machine is out of reach. A run there that waited
// for a locked SSH key opens the dialog that asks for its passphrase.
/** @param {string} dir @param {string[]} args @param {WsOptions} options */
export async function ws(dir, args, { timeout = RUN_TIMEOUT, on, again }) {
  const r = await tool("ws", ["-C", dir, ...args], { timeout, on });
  const key = on && LOCKED.exec(`${r.stderr}\n${r.stdout}`)?.[1];
  // A key its agent names without a file is one of those ssh-add takes by itself.
  if (key) openUnlock({ machine: on, key: key.startsWith("/") ? key : "", again });
  return r;
}

// Runs ws in dir for a change; resolves with {ok, error}: a failure names
// the machine and, when git could not sign in there, says how to let it.
/** @param {string} dir @param {string[]} args @param {WsOptions} options */
export async function wsCall(dir, args, options) {
  try {
    const r = await ws(dir, args, options);
    return r.code === 0 ? { ok: true } : { ok: false, error: failureOn(r, options.on) };
  } catch (e) {
    return { ok: false, error: explain(e.message, options.on) };
  }
}

// Runs ws in dir and resolves with its JSON; rejects with the failure (failureOn).
/** @param {string} dir @param {string[]} args @param {WsOptions} options */
export async function wsJSON(dir, args, options) {
  let r;
  try {
    r = await ws(dir, args, options);
  } catch (e) {
    throw new Error(explain(e.message, options.on));
  }
  const out = r.code === 0 ? json(r) : null;
  if (out === null) throw new Error(failureOn(r, options.on));
  return out;
}

export function json(r) {
  try {
    return JSON.parse(r.stdout);
  } catch {
    return null;
  }
}

// The message of a failed ws run: its last line on stderr.
export function failure(r) {
  const lines = r.stderr.trim().split("\n").filter(Boolean);
  return lines.at(-1)?.replace(/^ws: /, "") || `ws exited with code ${r.code}`;
}

// What git prints when it cannot sign in to a remote without asking: ws runs
// git with GIT_TERMINAL_PROMPT=0, and herdr-core there has no terminal either.
const AUTH = /Permission denied \(publickey|Host key verification failed|could not read Username for|terminal prompts disabled|fatal: Authentication failed for|Could not read from remote repository/;

// What ws prints when a key there waits for its passphrase (ws/internal/gitssh).
const LOCKED = /the SSH key (\S+) was not unlocked within/;

// explain names the machine in a failure of a run there, unless the text
// names it already as the mods' own messages do ("vps is out of reach…",
// "…on vps", "…to vps."); a repository of the machine's name ("api: error: …")
// does not count. output is all the run printed: when git could not sign in
// there, the text says how to let it.
/** @param {string} text @param {string | null} machine @param {string} [output] */
export function explain(text, machine, output = text) {
  if (!machine) return text;
  const m = machine.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  // The machine as a word of its own; "api:" leading a line is a repository.
  const named = new RegExp(`^On ${m}: |(^|\\s)${m}(\\s|[.,;](\\s|$)|$)|\\b(on|to) ${m}(?![\\w.-])`).test(text);
  const auth = LOCKED.test(output)
    ? ` Enter its passphrase in the dialog, or run ssh-add in a terminal on ${machine}, then try again.`
    : AUTH.test(output)
    ? ` git on ${machine} signs in with that machine's own keys: add its SSH key to the remote, or run gh auth setup-git there.`
    : "";
  return `${named ? "" : `On ${machine}: `}${text}${auth}`;
}

// failureOn is failure(r) of a run on machine, explained: the sign-in hint looks at all it printed.
/** @param {{ code: number, stdout: string, stderr: string }} r @param {string | null} machine */
export function failureOn(r, machine) {
  return explain(failure(r), machine, `${r.stderr}\n${r.stdout}`);
}

// commitAgent is the default agent ✦ Generate may name on a machine: the one
// of Agents settings when that machine has it installed (known: its
// knownAgents(); null here, where Agents settings lists this computer's).
/** @param {{ key: string, installed: boolean }[] | null} known @param {string | null} preferred */
export function commitAgent(known, preferred) {
  if (!preferred || !known) return preferred;
  return known.some((a) => a.key === preferred && a.installed) ? preferred : null;
}

// ws up runs setup commands such as npm ci.
export const UP_TIMEOUT = 600_000;

// upOutcome reads a `ws up --json` run: {res, error}. res is null when ws
// made nothing; with a failed setup it is there, worktrees kept, and error says what failed.
export function upOutcome(r) {
  const res = json(r);
  if (res === null) return { res: null, error: failure(r) };
  if (res.problems?.length > 0) return { res: null, error: res.problems.map((p) => `${p.repo ? p.repo + ": " : ""}${p.message}`).join("\n") };
  return { res, error: res.error || null };
}

// The last part of a path, for a space's name.
export const base = (path) => path.replace(/\/+$/, "").split("/").pop() || path;

// A setup command typed as words, such as "npm ci", and back.
export const words = (text) => text.trim().split(/\s+/).filter(Boolean);
export const unwords = (argv) => (argv ?? []).join(" ");
