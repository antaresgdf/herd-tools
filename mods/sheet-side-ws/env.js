// Generated from shared/env.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// Running herdr-tools' CLIs from a mod, here or on another machine (tools.js
// says where they are). Every CLI's API is checked once per machine; where
// the CLIs are missing or offer another API, the release these mods name
// (release.js) is installed first: here with the install script
// (bootstrap.js), on another machine with herdr-tools install -on from here.
import { checking, exec, notify, setShared, shared } from "herdr";
import { NOT_FOUND, apiProblem, lastLine, notInstalledMessage, toolCommand } from "./tools.js";
import { RELEASE } from "./release.js";
import { INSTALL, installArgs } from "./bootstrap.js";
import { KEYS } from "./contracts.js";

const INSTALL_TIMEOUT = 600_000; // exec's longest: a download of about 50 MB and its unpacking

/** @param {string} name @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} options */
function run(name, args, options) {
  const [command, argv] = toolCommand(name, args);
  const opts = {};
  if (options.cwd) opts.cwd = options.cwd;
  if (options.on) opts.on = options.on;
  if (options.timeout) opts.timeout = options.timeout;
  return exec(/** @type {string} */ (command), /** @type {string[]} */ (argv), opts);
}

// Machine ("" here) -> the install this copy started there; a failed one is tried again next time.
const installs = new Map();

// Several mods start at once and all find the CLIs missing: the install
// script lets one install at a time, and only the first mod to start it says
// so (shared KEYS.installing: machine -> when it started).
function first(key) {
  const started = /** @type {Record<string, number>} */ (shared(KEYS.installing) ?? {});
  if (Date.now() - (started[key] ?? 0) < INSTALL_TIMEOUT) return false;
  setShared(KEYS.installing, { ...started, [key]: Date.now() });
  return true;
}

function done(key) {
  const { [key]: _, ...rest } = /** @type {Record<string, number>} */ (shared(KEYS.installing) ?? {});
  setShared(KEYS.installing, rest);
}

function install(on) {
  const key = on ?? "";
  if (!installs.has(key)) {
    const where = on ? ` on ${on}` : "";
    const says = first(key);
    const say = (n) => { if (says) notify({ title: "herdr-tools", ...n }); };
    const job = (async () => {
      say({ body: `Installing herdr-tools ${RELEASE.version}${where}…`, level: "info" });
      let r;
      if (on) {
        await checkAPI("herdr-tools", null); // the machine gets the release in use here
        r = await run("herdr-tools", ["install", "-on", on], { timeout: INSTALL_TIMEOUT });
      } else {
        r = await exec("sh", ["-c", INSTALL, "herdr-tools-install", ...installArgs(RELEASE)], { timeout: INSTALL_TIMEOUT });
      }
      if (r.code !== 0) throw new Error(`installing herdr-tools${where}: ${lastLine(r)}`);
      // The install says when the login shell got ~/.local/bin: Herdr reads that PATH when it starts.
      const restart = /restart Herdr/.test(r.stdout);
      say({
        body: `herdr-tools ${RELEASE.version} is installed${where}.${restart ? " Restart Herdr so its programs find ws and git." : ""}`,
        level: "success",
        ...(restart && !on ? { action: { name: "app.restart" } } : {}),
      });
    })();
    job.then(() => { if (says) done(key); }, (e) => {
      installs.delete(key);
      if (says) done(key);
      say({ body: e.message, level: "error" });
    });
    installs.set(key, job);
  }
  return installs.get(key);
}

const version = (name, on) => run(name, name === "ws" ? ["version", "-json"] : ["version"], { on, timeout: 15_000 });

// CLI and machine -> the check of its API, made once; a failed check is made again next time.
const checks = new Map();

function checkAPI(name, on) {
  const key = `${name}\0${on ?? ""}`;
  if (!checks.has(key)) {
    const check = (async () => {
      let problem = apiProblem(name, on, await version(name, on));
      if (problem?.install && !checking()) {
        await install(on);
        problem = apiProblem(name, on, await version(name, on));
      }
      if (problem) throw new Error(problem.message);
    })();
    check.catch(() => checks.delete(key));
    checks.set(key, check);
  }
  return checks.get(key);
}

/**
 * Runs CLI `name` (ws, herdr-agents, herdr-tools) with `args` and resolves with
 * exec's result. Installs herdr-tools there first when it is missing or offers
 * another API. Rejects when that fails or the machine is out of reach.
 * @param {string} name @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} [options]
 */
export async function tool(name, args, options = {}) {
  await checkAPI(name, options.on ?? null);
  return run(name, args, options);
}

/**
 * Runs rg from herdr-tools' release on the machine, installing the release
 * first like tool() does.
 * @param {string[]} args @param {{ cwd?: string, on?: string | null, timeout?: number }} [options]
 */
export async function rg(args, options = {}) {
  await checkAPI("herdr-tools", options.on ?? null);
  const r = await run("rg", args, options);
  if (r.code === NOT_FOUND) throw new Error(notInstalledMessage("rg", options.on ?? null));
  return r;
}
