// A line diff (Myers' O(ND) algorithm) and its unified rendering, for
// comparing a file on disk with the editor's text.

// diffLines returns edit operations: [{op: " " | "-" | "+", line}].
export function diffLines(a, b) {
  const n = a.length, m = b.length, max = n + m;
  const v = new Int32Array(2 * max + 2);
  const trace = [];
  let found = false;
  for (let d = 0; d <= max && !found; d++) {
    trace.push(v.slice());
    for (let k = -d; k <= d; k += 2) {
      let x = k === -d || (k !== d && v[max + k - 1] < v[max + k + 1]) ? v[max + k + 1] : v[max + k - 1] + 1;
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) { x++; y++; }
      v[max + k] = x;
      if (x >= n && y >= m) { found = true; break; }
    }
  }
  const ops = [];
  let x = n, y = m;
  for (let d = trace.length - 1; d > 0; d--) {
    const vd = trace[d], k = x - y;
    const prevK = k === -d || (k !== d && vd[max + k - 1] < vd[max + k + 1]) ? k + 1 : k - 1;
    const px = vd[max + prevK], py = px - prevK;
    while (x > px && y > py) { ops.push({ op: " ", line: a[--x] }); y--; }
    if (x === px) ops.push({ op: "+", line: b[--y] });
    else ops.push({ op: "-", line: a[--x] });
  }
  while (x > 0 && y > 0) { ops.push({ op: " ", line: a[--x] }); y--; }
  return ops.reverse();
}

// unified renders a diff of two texts with `context` lines around changes,
// or "" when they are the same.
export function unified(before, after, { from = "a", to = "b", context = 3 } = {}) {
  const ops = diffLines(before.split("\n"), after.split("\n"));
  if (ops.every((o) => o.op === " ")) return "";
  const out = [`--- ${from}`, `+++ ${to}`];
  let i = 0, aLine = 1, bLine = 1;
  while (i < ops.length) {
    if (ops[i].op === " ") { i++; aLine++; bLine++; continue; }
    // A hunk: back up `context` lines, then run until `context*2` unchanged lines.
    const start = Math.max(0, i - context);
    let aStart = aLine - (i - start), bStart = bLine - (i - start);
    let end = i, quiet = 0;
    while (end < ops.length && quiet <= context * 2) {
      quiet = ops[end].op === " " ? quiet + 1 : 0;
      end++;
    }
    end = Math.min(ops.length, end - Math.max(0, quiet - context));
    const hunk = ops.slice(start, end);
    const aCount = hunk.filter((o) => o.op !== "+").length, bCount = hunk.filter((o) => o.op !== "-").length;
    out.push(`@@ -${aStart},${aCount} +${bStart},${bCount} @@`);
    for (const o of hunk) out.push(o.op + o.line);
    for (let j = i; j < end; j++) { if (ops[j].op !== "+") aLine++; if (ops[j].op !== "-") bLine++; }
    i = end;
  }
  return out.join("\n");
}
