// Agent activity: the changes of every agent's status, kept as one JSON line
// per change in a file per day, and the time each agent spent in each status.
// No "herdr" import: node tests load it.

export const KEEP_DAYS = 14;
export const STATUSES = ["working", "blocked", "done", "idle"];

const pad = (n) => String(n).padStart(2, "0");

// dayKey is the local date of a time: 2026-12-10.
export function dayKey(ms) {
  const d = new Date(ms);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// machineOf is the machine an agent runs on, from its address ("vps/t7"); null here.
export function machineOf(address) {
  const i = (address ?? "").indexOf("/");
  return i > 0 ? address.slice(0, i) : null;
}

// placeName names an agent's space with its machine when it is not this computer.
export function placeName(space, address) {
  const machine = machineOf(address);
  return machine ? `${space ?? "?"} · ${machine}` : (space ?? "?");
}

// bySpace groups agents by their space and machine: spaces of one name on two
// machines are two groups. [[label, agents]] in first-seen order.
export function bySpace(agents) {
  const groups = new Map();
  for (const a of agents) {
    const key = JSON.stringify([machineOf(a.address), a.space_name]);
    if (!groups.has(key)) groups.set(key, [placeName(a.space_name, a.address), []]);
    groups.get(key)[1].push(a);
  }
  return [...groups.values()];
}

// snapshot is what the recorder remembers of an agent.
const snapshot = (a) => ({
  status: a.status,
  space: a.space_name,
  tab: a.tab_name,
  program: a.program?.key ?? a.app ?? null,
});

// diffAgents compares the agents now with the last snapshot (address -> snapshot).
// It returns the changes as events and the new snapshot. An agent that
// appeared has from: null; one that went away has to: null.
export function diffAgents(prev, agents, now) {
  const next = new Map();
  const events = [];
  for (const a of agents) {
    const s = snapshot(a);
    next.set(a.address, s);
    const before = prev.get(a.address);
    if (!before || before.status !== s.status) {
      events.push({ t: now, agent: a.address, space: s.space, tab: s.tab, program: s.program, from: before?.status ?? null, to: s.status });
    }
  }
  for (const [address, before] of prev) {
    if (!next.has(address)) {
      events.push({ t: now, agent: address, space: before.space, tab: before.tab, program: before.program, from: before.status, to: null });
    }
  }
  return { events, next };
}

// parseLog reads a day's file; lines that aren't events are left out.
export function parseLog(text) {
  const out = [];
  for (const line of (text ?? "").split("\n")) {
    if (!line.trim()) continue;
    try {
      const e = JSON.parse(line);
      if (Number.isFinite(e.t) && typeof e.agent === "string") out.push(e);
    } catch {
      // a line cut by a crash
    }
  }
  return out;
}

export const serialize = (events) => events.map((e) => JSON.stringify(e)).join("\n") + (events.length ? "\n" : "");

// expired lists the day files older than keepDays.
export function expired(names, today, keepDays = KEEP_DAYS) {
  const cutoff = new Date(`${today}T00:00:00`);
  cutoff.setDate(cutoff.getDate() - keepDays + 1);
  const first = dayKey(cutoff.getTime());
  return names.filter((n) => /^\d{4}-\d{2}-\d{2}\.jsonl$/.test(n) && n.slice(0, 10) < first);
}

// durations adds up the time each agent spent in each status between from and
// until, from its events in time order. An agent's status before its first
// event in the range is unknown and not counted.
export function durations(events, from, until) {
  const agents = new Map();
  const sorted = [...events].sort((a, b) => a.t - b.t);
  for (const e of sorted) {
    let a = agents.get(e.agent);
    if (!a) {
      a = { agent: e.agent, space: e.space, tab: e.tab, program: e.program, status: null, since: null, total: 0, ms: { working: 0, blocked: 0, done: 0, idle: 0 } };
      agents.set(e.agent, a);
    }
    close(a, e.t, from, until);
    a.status = e.to;
    a.since = e.t;
    if (e.space) a.space = e.space;
    if (e.tab) a.tab = e.tab;
    if (e.program) a.program = e.program;
  }
  for (const a of agents.values()) close(a, until, from, until);
  return [...agents.values()].map(({ status, since, ...rest }) => rest)
    .filter((a) => a.total > 0)
    .sort((a, b) => b.ms.working - a.ms.working || b.total - a.total);
}

function close(a, t, from, until) {
  if (!a.status || a.since === null || !(a.status in a.ms)) return;
  const start = Math.max(a.since, from);
  const end = Math.min(t, until);
  if (end > start) {
    a.ms[a.status] += end - start;
    a.total += end - start;
  }
}

// span words a duration: "45s", "12m", "3h 05m".
export function span(ms) {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  return `${Math.floor(m / 60)}h ${pad(m % 60)}m`;
}

// lastStates are the agents the day's file last saw watched: address -> snapshot.
// An agent whose last event is to: null (gone, or no longer watched) is left out.
export function lastStates(events) {
  const last = new Map();
  for (const e of [...events].sort((a, b) => a.t - b.t)) last.set(e.agent, e);
  const out = new Map();
  for (const [agent, e] of last) {
    if (e.to !== null && e.to !== undefined) out.set(agent, { status: e.to, space: e.space, tab: e.tab, program: e.program });
  }
  return out;
}

// ActivityLog is the day's events and what is still to be written. It holds
// no files: the caller reads the day's file into load() and writes writes().
//
//   - Agents seen before load() are compared once the file is read.
//   - load() takes the agents' last states from the file, so reloading the
//     mod adds no events for agents whose status didn't change.
//   - stop() ends every watched agent (Herdr quits, the block goes), so time
//     while nothing watched is not counted.
//   - A new day starts its file with every agent's status at midnight.
export class ActivityLog {
  constructor(now) {
    this.day = dayKey(now);
    this.events = [];
    this.prev = new Map();
    this.pending = []; // observations before load()
    this.ready = false;
    this.dirty = false;
    this.carried = null; // the previous day's events, still to be written
  }

  load(text) {
    this.events = parseLog(text);
    this.prev = lastStates(this.events);
    this.ready = true;
    const pending = this.pending;
    this.pending = [];
    for (const { list, now } of pending) this.observe(list, now);
  }

  observe(list, now) {
    if (!this.ready) {
      this.pending.push({ list, now });
      return;
    }
    const today = dayKey(now);
    if (today !== this.day) this.rollOver(today, now);
    const { events, next } = diffAgents(this.prev, list, now);
    this.prev = next;
    if (events.length) {
      this.events.push(...events);
      this.dirty = true;
    }
  }

  stop(now) {
    if (!this.ready || this.prev.size === 0) return;
    for (const [agent, s] of this.prev) {
      this.events.push({ t: now, agent, space: s.space, tab: s.tab, program: s.program, from: s.status, to: null, stop: true });
    }
    this.prev = new Map();
    this.dirty = true;
  }

  rollOver(today, now) {
    this.carried = { day: this.day, text: serialize(this.events) };
    this.day = today;
    const start = new Date(now);
    start.setHours(0, 0, 0, 0);
    this.events = [...this.prev].map(([agent, s]) => ({ t: start.getTime(), agent, space: s.space, tab: s.tab, program: s.program, from: s.status, to: s.status }));
    this.dirty = true;
  }

  // writes returns the files to write, [{day, text}], and forgets them;
  // failed() puts one back.
  writes() {
    const out = [];
    if (this.carried) out.push(this.carried);
    if (this.ready && this.dirty) out.push({ day: this.day, text: serialize(this.events) });
    this.carried = null;
    this.dirty = false;
    return out;
  }

  failed(write) {
    if (write.day === this.day) this.dirty = true;
    else this.carried = write;
  }
}

// serial makes a function whose calls run one after another, each after the
// previous one settled: a later write never finishes before an earlier one.
export function serial(fn) {
  let last = Promise.resolve();
  return () => {
    last = last.then(fn, fn);
    return last;
  };
}
