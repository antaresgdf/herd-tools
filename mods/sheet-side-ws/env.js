// Generated from shared/env.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// Running herdr-tools' CLIs from a mod, here or on another machine (tools.js
// says where they are). Every CLI's API is checked once per machine.
import { exec } from "herdr";
import { NOT_FOUND, apiProblem, notInstalledMessage, toolCommand } from "./tools.js";

/** @param {string} name @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} options */
function run(name, args, options) {
  const [command, argv] = toolCommand(name, args);
  const opts = {};
  if (options.cwd) opts.cwd = options.cwd;
  if (options.on) opts.on = options.on;
  if (options.timeout) opts.timeout = options.timeout;
  return exec(/** @type {string} */ (command), /** @type {string[]} */ (argv), opts);
}

// CLI and machine -> the check of its API, made once; a failed check is made again next time.
const checks = new Map();

function checkAPI(name, on) {
  const key = `${name}\0${on ?? ""}`;
  if (!checks.has(key)) {
    const check = run(name, name === "ws" ? ["version", "-json"] : ["version"], { on, timeout: 15_000 }).then((r) => {
      const problem = apiProblem(name, on, r);
      if (problem) throw new Error(problem);
    });
    check.catch(() => checks.delete(key));
    checks.set(key, check);
  }
  return checks.get(key);
}

/**
 * Runs CLI `name` (ws, herdr-agents, herdr-tools) with `args` and resolves with
 * exec's result. Rejects when it is not installed there, offers another API, or
 * the machine is out of reach.
 * @param {string} name @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} [options]
 */
export async function tool(name, args, options = {}) {
  await checkAPI(name, options.on ?? null);
  return run(name, args, options);
}

/**
 * Runs rg from herdr-tools' release on the machine. rg has no API to check;
 * a missing rg rejects like a missing CLI.
 * @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} [options]
 */
export async function rg(args, options = {}) {
  const r = await run("rg", args, options);
  if (r.code === NOT_FOUND) throw new Error(notInstalledMessage("rg", options.on ?? null));
  return r;
}
