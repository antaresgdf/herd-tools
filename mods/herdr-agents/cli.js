// Running the herdr-agents CLI (herdr-tools/ws) from the mod, and the plan
// limits every view shares.
import { setShared, shared } from "herdr";
import { tool } from "./env.js";
import { FORMAT, LIMITS, SETTINGS, answered, asking, enabledProviders, merged, toAsk, usageSettings } from "./usage.js";

// cli runs herdr-agents and resolves with its JSON; rejects with its error.
export async function cli(args, timeout = 30_000) {
  const r = await tool("herdr-agents", args, { timeout });
  if (r.code !== 0) {
    const line = r.stderr.trim().split("\n").filter(Boolean).at(-1);
    throw new Error(line?.replace(/^herdr-agents: /, "") || `herdr-agents exited with code ${r.code}`);
  }
  try {
    return JSON.parse(r.stdout);
  } catch {
    throw new Error("herdr-agents printed no JSON");
  }
}

let inFlight = null;

// fetchLimits asks the enabled providers whose time has come (see toAsk) and
// shares the reports (shared LIMITS: {format, at, reports, asks, error}).
// force: the person asked; providers waiting after a refusal still wait.
// Calls while one runs share it.
export function fetchLimits({ force = false } = {}) {
  inFlight ??= (async () => {
    const settings = usageSettings(shared(SETTINGS));
    const enabled = enabledProviders(settings);
    const prev = /** @type {any} */ (shared(LIMITS));
    // State of an older format goes, its waits included.
    const state = prev?.format === FORMAT ? prev : { format: FORMAT, at: null, reports: [], asks: {}, error: null };
    const reports = state.reports.filter((r) => enabled.includes(r.provider));
    const keys = toAsk(state, enabled, settings.interval, Date.now(), force);
    if (keys.length === 0) {
      if (state !== prev || reports.length !== state.reports.length) setShared(LIMITS, { ...state, reports });
      return;
    }
    const asks = { ...state.asks };
    for (const key of keys) asks[key] = asking(asks[key], Date.now());
    setShared(LIMITS, { ...state, reports, asks });

    let fresh;
    let error = null;
    try {
      ({ reports: fresh } = await cli(["limits", "-providers", keys.join(",")]));
    } catch (e) {
      error = e.message;
      fresh = keys.map((provider) => ({ provider, windows: [], code: "cli", error: e.message }));
    }
    const now = Date.now();
    for (const r of fresh) asks[r.provider] = answered(asks[r.provider], r, now);
    setShared(LIMITS, { format: FORMAT, at: now, reports: merged(reports, fresh, enabled), asks, error });
  })().finally(() => { inFlight = null; });
  return inFlight;
}
