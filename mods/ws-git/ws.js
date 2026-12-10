// Running the ws CLI from the mod: every screen goes through these.
import { tool } from "./env.js";

// Runs ws in dir, on a machine when `on` names one. Rejects when ws is not
// installed there, offers another API, or the machine is out of reach.
export async function ws(dir, args, { timeout, on } = /** @type {{ timeout?: number, on?: string | null }} */ ({})) {
  return tool("ws", ["-C", dir, ...args], { timeout, on });
}

// Runs ws in dir for a change; resolves with {ok, error}.
export async function wsCall(dir, args, options) {
  try {
    const r = await ws(dir, args, options);
    return r.code === 0 ? { ok: true } : { ok: false, error: failure(r) };
  } catch (e) {
    return { ok: false, error: e.message };
  }
}

// Runs ws in dir and resolves with its JSON; rejects with the failure.
export async function wsJSON(dir, args, options) {
  const r = await ws(dir, args, options);
  const out = r.code === 0 ? json(r) : null;
  if (out === null) throw new Error(failure(r));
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
