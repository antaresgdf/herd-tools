// Requests between the editor's copies (open this line, apply these edits,
// save), kept as a short queue in shared state: one slot would lose all but
// the last of several requests made at once (a rename across open files).

const KEEP_MS = 60000;
const LIMIT = 100;

// post returns the queue with req added, dropping requests older than a minute.
export function post(queue, req, now = Date.now()) {
  const kept = (Array.isArray(queue) ? queue : []).filter((r) => now - r.at < KEEP_MS);
  const id = `${now.toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
  return [...kept, { ...req, id, at: now }].slice(-LIMIT);
}

// take returns the requests for a copy, in the order they were made, that it
// has not handled yet (their ids are in `handled`), and records them there.
export function take(queue, isMine, handled) {
  const out = [];
  for (const r of Array.isArray(queue) ? queue : []) {
    if (handled.has(r.id) || !isMine(r)) continue;
    handled.add(r.id);
    out.push(r);
  }
  return out;
}

// fresh says whether a request is recent enough to act on when a copy
// starts: a tab restored later must not replay an old request.
export function fresh(req, now = Date.now(), within = 30000) {
  return now - req.at < within;
}
