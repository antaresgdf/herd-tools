// Plan limits of the coding agents: which agents have them here, settings,
// when to ask again, and how to word what `herdr-agents limits` reports.
// No "herdr" import: node tests load it.

// shared: {providers: {key: on}, interval}. providers holds only the person's
// choices that differ from what was found. agents.usage, the key before it,
// saved every provider as chosen and is not read.
export const SETTINGS = "agents.limits.settings";
export const FOUND = "agents.limits.found"; // shared: {at, providers: [provider], error}; see describe
export const LIMITS = "agents.limits"; // shared: {format, at, reports, asks, error}
export const FORMAT = 3; // of the shared state: an ask per provider; windows with group, scope, severity and active
// shared: {machine: {asks, reports}}: the limits herdr-agents read on other machines, asked as here (toAsk).
export const MACHINE_LIMITS = "agents.limits.machines";
export const REFRESH = "agents.limits.refresh"; // shared: a new value asks the panel to fetch now
export const INTERVALS = [1, 5, 10, 15, 30]; // minutes
// Claude's usage endpoint refuses frequent asks, and other apps (Orca, Claude
// Code's /usage) ask it with the same sign-in, so the default is not 1 minute.
export const DEFAULT_INTERVAL = 5;
const MAX_BACKOFF_MIN = 60;
// Answers that refuse the ask itself: the wait doubles after each.
const REFUSED = new Set(["rate_limited", "network"]);
// Answers that say nothing new about the plan: the last numbers stay on screen.
const TRANSIENT = new Set([...REFUSED, "http", "cli"]);

// FOUND_TTL: how long the agents found stay true. Finding them reads the
// sign-ins and asks the shell which agents are installed.
export const FOUND_TTL = 5 * 60_000;

// describe joins `herdr-agents limits detect` ([{provider, signed_in}], the
// agents herdr-agents can ask, in its order) with Herdr's knownAgents():
// [{key, name, icon, tint, signed_in, installed}]. An agent Herdr does not
// list keeps its key as name and has no icon.
export function describe(detected, programs) {
  return (detected ?? []).map(({ provider, signed_in }) => {
    const program = (programs ?? []).find((p) => p.key === provider);
    return { key: provider, name: program?.name ?? provider, icon: program?.icon ?? null, tint: program?.tint ?? false,
      signed_in: Boolean(signed_in), installed: Boolean(program?.installed) };
  });
}

// usageSettings reads the shared settings for the agents found: an agent is
// on when the person turned it on, or, without their choice, when it keeps a
// sign-in with plan limits here. Every DEFAULT_INTERVAL minutes by default.
export function usageSettings(raw, found) {
  const providers = {};
  for (const p of found?.providers ?? []) providers[p.key] = raw?.providers?.[p.key] ?? p.signed_in;
  const interval = INTERVALS.includes(raw?.interval) ? raw.interval : DEFAULT_INTERVAL;
  return { providers, interval };
}

// enabledProviders are the keys of the agents that are on, in the order found.
export const enabledProviders = (settings) => Object.keys(settings.providers).filter((key) => settings.providers[key]);

// withChoice is the shared settings after the person turns an agent on or
// off. A choice the same as the default (signedIn) is dropped, so the agent
// follows its sign-in again: on when it signs in, off when it signs out.
export function withChoice(raw, key, on, signedIn) {
  const { [key]: _, ...rest } = raw?.providers ?? {};
  return { ...raw, providers: on === signedIn ? rest : { ...rest, [key]: on } };
}

// hasPlanLimits is false for the report of an agent signed in without a plan
// that has limits (an API key, a login without a subscription): the sidebar
// and Activity leave it out. Settings still show why. No report yet: true.
export const hasPlanLimits = (report) => report?.code !== "unsupported";

// listed are the agents the Usage settings show: those that are on, signed
// in or installed here, or signed in on another machine (elsewhere: provider
// keys). An agent herdr-agents can ask but nobody uses stays out.
export const listed = (found, settings, elsewhere = []) =>
  (found?.providers ?? []).filter((p) => settings.providers[p.key] || p.signed_in || p.installed || elsewhere.includes(p.key));

// signedInElsewhere are the providers some reachable machine keeps a sign-in for (its limits detect).
/** @param {Record<string, { signedIn?: string[] }>} machines @param {string[]} reachable */
export const signedInElsewhere = (machines, reachable) =>
  [...new Set(reachable.flatMap((m) => machines?.[m]?.signedIn ?? []))];

// seriesSlot is where an agent's color comes in a palette: its place among
// the agents found, so it keeps its color whatever the ranking; an agent not
// found comes after them.
export function seriesSlot(providers, key) {
  const i = (providers ?? []).findIndex((p) => p.key === key);
  return i < 0 ? (providers ?? []).length : i;
}

// An ask is one provider's schedule: {at, failures, refused, until}. at is
// when it was last asked, failures how far the wait is doubled, refused
// whether the last answer refused the ask, until the end of its Retry-After.

// waitMin is the interval doubled per failure, up to an hour (or the interval, when longer).
export const waitMin = (intervalMin, failures) =>
  Math.min(intervalMin * 2 ** failures, Math.max(intervalMin, MAX_BACKOFF_MIN));

// nextAsk is when a provider is asked again on schedule. Computed from the
// current interval, so a new interval applies at once.
export function nextAsk(ask, intervalMin) {
  if (!ask) return -Infinity;
  return Math.max(ask.at + waitMin(intervalMin, ask.failures ?? 0) * 60_000, ask.until ?? 0);
}

// toAsk lists the enabled providers to ask now: on schedule, those whose time
// has come; when the person asks (force), every one except a provider still
// waiting after a refusal, because asking it again only prolongs the refusal.
export function toAsk(state, enabled, intervalMin, now, force = false) {
  const asks = state?.format === FORMAT ? state.asks ?? {} : {};
  return enabled.filter((key) => {
    const ask = asks[key];
    return !ask || (force && !ask.refused) || now >= nextAsk(ask, intervalMin);
  });
}

// asking marks providers as asked now, before the answer, so another copy of
// the panel does not ask them too.
export const asking = (ask, now) => ({ failures: 0, refused: false, until: 0, ...ask, at: now });

// answered is a provider's ask after its answer. A refusal doubles the wait
// and keeps Retry-After (0 or absent means none). Any other answer takes one
// doubling back, so the asks return to the interval step by step instead of
// running into the limit again at once.
export function answered(ask, report, now) {
  const failures = ask?.failures ?? 0;
  if (REFUSED.has(report.code)) {
    return { at: now, failures: failures + 1, refused: true, until: now + Math.max(0, report.retry_after ?? 0) * 1000 };
  }
  return { at: now, failures: Math.max(0, failures - 1), refused: false, until: 0 };
}

// merged are the reports of the enabled providers, in their order: a fresh
// report replaces the last one, except that a transient failure keeps the
// last numbers on screen, with the failure. Not those of another account: after
// a new sign-in they say nothing about this one.
export function merged(last, fresh, enabled) {
  return enabled.flatMap((key) => {
    const before = last.find((r) => r.provider === key);
    const now = fresh.find((r) => r.provider === key);
    if (!now) return before ? [before] : [];
    const other = now.account && before?.account && now.account !== before.account;
    if (TRANSIENT.has(now.code) && before?.windows?.length && !other) {
      // The account stays too: other machines' limits are told apart by it.
      const account = now.account || before.account;
      return [{ ...now, plan: now.plan || before.plan, ...(account ? { account } : {}), windows: before.windows, fetched_at: before.fetched_at }];
    }
    return [now];
  });
}

// resetIn words the time until a window starts over: "<1m", "42m", "1h 40m", "2d 4h".
export function resetIn(resetsAt, now) {
  if (!resetsAt) return "";
  const ms = Date.parse(resetsAt) - now;
  if (!Number.isFinite(ms)) return "";
  const minutes = Math.max(0, Math.round(ms / 60_000));
  if (minutes < 1) return "<1m";
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return minutes % 60 ? `${hours}h ${minutes % 60}m` : `${hours}h`;
  const days = Math.floor(hours / 24);
  return hours % 24 ? `${days}d ${hours % 24}h` : `${days}d`;
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const two = (n) => String(n).padStart(2, "0");

// resetAt words when a window starts over, in local time: "17:20" today,
// "Sat 07:00" within a week, "Dec 17" later.
export function resetAt(resetsAt, now) {
  const t = Date.parse(resetsAt ?? "");
  if (!Number.isFinite(t)) return "";
  const at = new Date(t);
  const clock = `${two(at.getHours())}:${two(at.getMinutes())}`;
  const today = new Date(now);
  if (at.toDateString() === today.toDateString()) return clock;
  if (t - now < 6 * 86_400_000) return `${DAYS[at.getDay()]} ${clock}`;
  return `${MONTHS[at.getMonth()]} ${at.getDate()}`;
}

export const percent = (used) => `${Math.round(Math.max(0, used))}%`;

// windowLevel is how close a window is to its limit: the higher of the
// provider's own word and the thresholds 70% and 90%.
export function windowLevel(w) {
  const byPercent = w.used_percent >= 90 ? 2 : w.used_percent >= 70 ? 1 : 0;
  const word = String(w.severity ?? "").toLowerCase();
  const bySeverity = !word || word === "normal" ? 0 : /crit|exceed|reach|block/.test(word) ? 2 : 1;
  return ["normal", "warning", "critical"][Math.max(byPercent, bySeverity)];
}

export const GROUPS = ["session", "weekly", "extra", "other"];
export const GROUP_LABELS = { session: "Session", weekly: "Weekly", extra: "Extra usage", other: "Other" };

// byGroup orders windows: session, weekly, extra, other; the provider's order within a group.
export const byGroup = (windows) => [...(windows ?? [])]
  .map((w, i) => ({ w, i }))
  .sort((a, b) => (GROUPS.indexOf(a.w.group) + 1 || 9) - (GROUPS.indexOf(b.w.group) + 1 || 9) || a.i - b.i)
  .map(({ w }) => w);

// needsAttention: a window that gets a row of its own in the sidebar.
export const needsAttention = (w) => w.active || windowLevel(w) !== "normal";

// slots picks what the sidebar shows: the session window and the fullest
// weekly one; other windows that need attention get rows of their own.
export function slots(report) {
  const windows = report?.windows ?? [];
  const fullest = (group) => windows.filter((w) => w.group === group)
    .reduce((top, w) => (!top || w.used_percent > top.used_percent ? w : top), null);
  const session = fullest("session");
  const weekly = fullest("weekly");
  const attention = byGroup(windows).filter((w) => w !== session && w !== weekly && needsAttention(w));
  return { session, weekly, attention };
}

// sidebarWindows are a provider's sidebar rows, in order: session, weekly,
// then those that need attention. The tooltip and Activity show every window.
export function sidebarWindows(report) {
  const { session, weekly, attention } = slots(report);
  return [session, weekly, ...attention].filter(Boolean);
}

// railText is a provider's limits on the narrow rail: "13·8".
export function railText(report) {
  const { session, weekly } = slots(report);
  const parts = [session, weekly].filter(Boolean).map((w) => String(Math.round(w.used_percent)));
  return parts.length ? parts.join("·") : "–";
}

// railLevel is the level of the window closest to its limit.
export function railLevel(report) {
  const order = ["normal", "warning", "critical"];
  return (report?.windows ?? []).map(windowLevel).reduce((a, b) => (order.indexOf(b) > order.indexOf(a) ? b : a), "normal");
}

// problem words why a report has no numbers.
export function problem(report) {
  switch (report.code) {
    case undefined:
    case null:
    case "":
      return null;
    case "signed_out": return "Not signed in";
    case "expired": return "Sign-in expired: start the agent";
    case "unsupported": return "No plan limits";
    case "unauthorized": return "Sign-in refused: log in again";
    case "rate_limited": return "Asked too often: waiting";
    case "network": return "Offline";
    default: return "Could not read limits";
  }
}

// machineProviders are the providers other machines are asked for: those on
// here, by the same switches. A provider signed in only on a machine is listed
// in the Usage settings (listed, signedInElsewhere) to be turned on.
/** @param {any} raw shared SETTINGS @param {any} found shared FOUND */
export const machineProviders = (raw, found) => enabledProviders(usageSettings(raw, found));

// MACHINE_STALE_INTERVALS: a machine's report older than this many intervals
// (it has not answered since) is not shown as its limits.
export const MACHINE_STALE_INTERVALS = 3;

// machineExtras are the limits of other machines to show beside this
// computer's: [{machine, report}], only providers in keys and reports with
// windows. An account whose limits show already, here or from another
// machine, shows once (reports name it by account); one that could not be read
// here (no windows) does not hide a machine's numbers. A sign-in that names no
// account shows per machine.
/**
 * @param {any[]} local @param {Record<string, { reports?: any[] }>} machines @param {string[]} reachable @param {string[]} keys
 * @param {number} [since] reports fetched before this time (ms) are stale and left out
 */
export function machineExtras(local, machines, reachable, keys, since = -Infinity) {
  const seen = new Set((local ?? []).filter((r) => r.account && r.windows?.length).map((r) => `${r.provider}\0${r.account}`));
  const out = [];
  for (const machine of [...reachable].sort()) {
    for (const report of machines?.[machine]?.reports ?? []) {
      if (!keys.includes(report.provider) || !hasPlanLimits(report) || !report.windows?.length) continue;
      if (report.fetched_at && Date.parse(report.fetched_at) < since) continue;
      if (report.account) {
        const key = `${report.provider}\0${report.account}`;
        if (seen.has(key)) continue;
        seen.add(key);
      }
      out.push({ machine, report });
    }
  }
  return out;
}

// shownHere says whether this computer's report of a provider shows: one not
// signed in here whose limits another machine shows (elsewhere: the providers
// machineExtras shows) shows there only; while no machine shows them, the row
// here says why.
/** @param {any} report @param {string[]} elsewhere */
export const shownHere = (report, elsewhere) =>
  hasPlanLimits(report) && !(report?.code === "signed_out" && elsewhere.includes(report.provider));
