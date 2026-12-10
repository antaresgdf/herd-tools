// Fuzzy matching for Quick Open and symbol lists: the query's characters in
// order, case-insensitively. Matches at word starts and in a row score
// higher, and a match inside the file name beats one spread over folders.

const SEPARATOR = new Set(["/", "\\", "_", "-", ".", " ", ":"]);

function isUpper(c) {
  return c !== c.toLowerCase() && c === c.toUpperCase();
}

// matchScore scores query against target, or returns null when query is not
// a subsequence of target. positions lists the matched indexes of target.
export function matchScore(query, target) {
  const q = query.toLowerCase(), t = target.toLowerCase();
  if (!q) return { score: 0, positions: [] };
  // latest[k]: the last index where q[k] can match and still leave room for
  // the rest of the query; a pick past it would make the match fail.
  const latest = new Array(q.length);
  let k = q.length - 1;
  for (let i = t.length - 1; i >= 0 && k >= 0; i--) if (t[i] === q[k]) latest[k--] = i;
  if (k >= 0) return null;
  const wordStart = (i) => i === 0 || SEPARATOR.has(target[i - 1]) || (isUpper(target[i]) && !isUpper(target[i - 1]));
  const positions = [];
  let score = 0, from = 0, run = 0;
  for (k = 0; k < q.length; k++) {
    // Prefer continuing a run, then the first word start, then the first match.
    let pick = -1, first = -1;
    for (let i = from; i <= latest[k]; i++) {
      if (t[i] !== q[k]) continue;
      if (first < 0) first = i;
      if (i === from && positions.length) { pick = i; break; }
      if (wordStart(i)) { pick = i; break; }
    }
    if (pick < 0) pick = first;
    const consecutive = positions.length > 0 && positions[positions.length - 1] === pick - 1;
    run = consecutive ? run + 1 : 0;
    score += 1 + (wordStart(pick) ? 8 : 0) + (consecutive ? 5 + run : 0) + (target[pick] === query[k] ? 1 : 0);
    if (!positions.length) score -= Math.min(pick, 10) * 0.2;
    positions.push(pick);
    from = pick + 1;
  }
  return { score, positions };
}

// scorePath scores a relative path: the file name first, the whole path
// when the query names folders too (contains a slash) or the name misses.
export function scorePath(query, path) {
  const slash = path.lastIndexOf("/");
  const name = path.slice(slash + 1);
  if (!query.includes("/")) {
    const m = matchScore(query, name);
    if (m) return { score: m.score * 2 + (name.toLowerCase() === query.toLowerCase() ? 50 : 0), positions: m.positions.map((p) => p + slash + 1) };
  }
  return matchScore(query, path);
}

// rank orders items by score of key(item) against query, best first; ties go
// to the shorter key, then alphabetically. Items that don't match are dropped.
export function rank(query, items, key, { limit = 200, scorer = scorePath } = {}) {
  const out = [];
  for (const item of items) {
    const k = key(item);
    const m = scorer(query, k);
    if (m) out.push({ item, score: m.score, positions: m.positions, key: k });
  }
  out.sort((a, b) => b.score - a.score || a.key.length - b.key.length || a.key.localeCompare(b.key));
  return out.slice(0, limit);
}

// parseLocation splits "path:line:col" typed in Quick Open.
export function parseLocation(query) {
  const m = /^(.*?)(?::(\d+))?(?::(\d+))?$/.exec(query.trim());
  return { query: m[1], line: m[2] ? Number(m[2]) : null, column: m[3] ? Number(m[3]) : null };
}
