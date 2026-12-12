// Token totals from `herdr-agents tokens`: by provider, by day, by model and
// by project folder. No "herdr" import: node tests load it.

const empty = () => ({ input: 0, output: 0, cache_read: 0, cache_write: 0, turns: 0, cost: 0, unpriced: 0 });

function add(sum, row) {
  sum.input += row.input;
  sum.output += row.output;
  sum.cache_read += row.cache_read;
  sum.cache_write += row.cache_write;
  sum.turns += row.turns;
  if (row.cost === null || row.cost === undefined) sum.unpriced += row.input + row.output + row.cache_read + row.cache_write;
  else sum.cost += row.cost;
}

export const tokensOf = (s) => s.input + s.output + s.cache_read + s.cache_write;

// days lists every date from since to today, so quiet days show as gaps.
export function days(since, today) {
  const out = [];
  const d = new Date(`${since}T00:00:00`);
  const end = new Date(`${today}T00:00:00`);
  while (d <= end && out.length < 400) {
    out.push(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`);
    d.setDate(d.getDate() + 1);
  }
  return out;
}

const base = (path) => (path || "").replace(/\/+$/, "").split("/").pop() || path || "(unknown)";

// summarize groups rows. top limits the model and project lists.
export function summarize(rows, since, today, top = 8) {
  const providers = {};
  const byDay = new Map(days(since, today).map((d) => [d, {}]));
  const models = new Map();
  const projects = new Map();
  const total = empty();
  for (const r of rows) {
    add(total, r);
    add((providers[r.provider] ??= empty()), r);
    const day = byDay.get(r.day);
    if (day) add((day[r.provider] ??= empty()), r);
    const mk = `${r.provider}\u0000${r.model}`;
    if (!models.has(mk)) models.set(mk, { provider: r.provider, model: r.model, ...empty() });
    add(models.get(mk), r);
    const pk = r.project || "";
    if (!projects.has(pk)) projects.set(pk, { path: pk, name: base(pk), ...empty() });
    add(projects.get(pk), r);
  }
  const rank = (a, b) => b.cost - a.cost || tokensOf(b) - tokensOf(a);
  return {
    total,
    providers,
    days: [...byDay].map(([day, by]) => ({ day, by })),
    models: [...models.values()].sort(rank).slice(0, top),
    projects: [...projects.values()].sort(rank).slice(0, top),
  };
}

// compact words a count: 950, 12.3k, 4.1M, 2.0B.
export function compact(n) {
  const a = Math.abs(n);
  if (a < 1000) return String(Math.round(n));
  if (a < 1e6) return `${(n / 1e3).toFixed(a < 1e4 ? 1 : 0)}k`;
  if (a < 1e9) return `${(n / 1e6).toFixed(a < 1e7 ? 1 : 0)}M`;
  return `${(n / 1e9).toFixed(1)}B`;
}

export function money(usd) {
  if (usd >= 100) return `$${Math.round(usd)}`;
  return `$${usd.toFixed(2)}`;
}

// withMachines adds the token rows other machines' herdr-agents read to this
// computer's: a project folder there is named "machine:folder". results:
// [{machine, tokens}] or [{machine, error}]. Returns the rows, the earliest
// day, and what failed.
/** @param {any} local @param {{ machine: string, tokens?: any, error?: string }[]} results */
export function withMachines(local, results) {
  const rows = [...(local?.rows ?? [])];
  const errors = [];
  let since = local?.since || null;
  let pricing = local?.pricing_error || null;
  for (const { machine, tokens, error } of results) {
    if (error) { errors.push(`${machine}: ${error}`); continue; }
    for (const r of tokens.rows ?? []) rows.push({ ...r, project: `${machine}:${r.project}` });
    if (tokens.since && (!since || tokens.since < since)) since = tokens.since;
    // Costs here may be fine while one machine has none: that is said of the machine.
    if (tokens.pricing_error) errors.push(`${machine}: no cost estimate (${tokens.pricing_error})`);
  }
  return { ...local, rows, since, pricing_error: pricing, machine_errors: errors };
}
