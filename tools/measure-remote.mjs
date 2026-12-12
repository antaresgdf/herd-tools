// Measures what the mods pay for a machine from `hc machine ls`, through the
// same herdr-core the mods' exec goes through:
//   node tools/measure-remote.mjs MACHINE [REPO]   (make measure-remote M=MACHINE [R=REPO])
// REPO: a git repository on the machine for the git status row. Prints a
// Markdown table.
// Only runs that worked are timed: the table says how many failed and why, and
// the exit code is 1 then.
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const run = promisify(execFile);
const [machine, repo] = process.argv.slice(2);
if (!machine) {
  console.error("usage: node tools/measure-remote.mjs MACHINE [REPO]");
  process.exit(2);
}

// hc runs argv on the machine; resolves with seconds taken and the result.
async function hc(argv, { stdin } = {}) {
  const start = performance.now();
  const child = run("hc", ["exec", "--on", machine, "--timeout", "600", ...(stdin ? ["-i"] : []), "--", ...argv], { maxBuffer: 64 << 20 });
  if (stdin) {
    child.child.stdin.on("error", () => { /* hc ended before it read all: its exit code says why */ });
    child.child.stdin.end(stdin);
  }
  let ok = true, out = "";
  try {
    out = (await child).stdout;
  } catch (e) {
    ok = false;
    out = String(e.stdout || e.stderr || e.message);
  }
  return { s: (performance.now() - start) / 1000, ok, out };
}

const median = (xs) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)];
const fmt = (s) => `${s.toFixed(2)} s`;

let failures = 0;

// times runs argv n times one after another and words how long the runs that worked took.
async function times(n, argv, options) {
  const xs = [], failed = [];
  for (let i = 0; i < n; i++) {
    const r = await hc(argv, options);
    if (r.ok) xs.push(r.s); else failed.push(r.out.trim().split("\n").at(-1));
  }
  failures += failed.length;
  const why = failed.length ? `${failed.length} of ${n} failed: ${failed[0]}` : "";
  if (!xs.length) return why;
  const took = n === 1 ? fmt(xs[0]) : `${fmt(median(xs))} (min ${fmt(Math.min(...xs))}, max ${fmt(Math.max(...xs))}, n=${xs.length})`;
  return [took, why].filter(Boolean).join("; ");
}

// prepare runs what a measurement needs first; without it there is nothing to measure.
async function prepare(argv, options) {
  const r = await hc(argv, options);
  if (!r.ok) throw new Error(`${argv[0]} on ${machine} failed: ${r.out.trim()}`);
  return r.out.trim();
}

const rows = [];
rows.push(["`hc exec -- true`", await times(10, ["true"])]);

const tmp = await prepare(["mktemp", "-d"]).catch((e) => e);
if (typeof tmp !== "string" || !tmp.startsWith("/")) {
  console.error(tmp instanceof Error ? tmp.message : `mktemp on ${machine} printed ${tmp}`);
  process.exit(1);
}
try {
  const mb = "x".repeat(1 << 20);
  await prepare(["sh", "-c", 'cat > "$1"', "sh", `${tmp}/a`], { stdin: mb });
  rows.push(["read a 1 MB file (`cat`)", await times(5, ["cat", `${tmp}/a`])]);
  const files = Array.from({ length: 10 }, (_, i) => `${tmp}/f${i}`);
  await prepare(["touch", ...files]);
  // GNU stat first, then BSD's (macOS).
  rows.push(["stat 10 files in one exec", await times(5, ["sh", "-c", 'stat -c "%s %Y" "$@" 2>/dev/null || stat -f "%z %m" "$@"', "sh", ...files])]);
  rows.push(["write 1 MB through `-i` (`cat >`)", await times(1, ["sh", "-c", 'cat > "$1"', "sh", `${tmp}/b`], { stdin: mb })]);
} catch (e) {
  failures++;
  rows.push(["files of 1 MB and stat", `not measured: ${e.message}`]);
} finally {
  await hc(["rm", "-rf", tmp]);
}

if (repo) rows.push([`\`git status\` in ${repo}`, await times(5, ["git", "-C", repo, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all"])]);

// herdr-core's limit: execs past it are refused at once, not queued.
const start = performance.now();
const parallel = await Promise.all(Array.from({ length: 20 }, () => hc(["sleep", "2"])));
const refused = parallel.filter((r) => !r.ok);
rows.push(["20 parallel `sleep 2`", `${fmt((performance.now() - start) / 1000)}, ${refused.length} refused${refused[0] ? `: ${refused[0].out.trim()}` : ""}`]);

const uname = (await hc(["uname", "-srm"])).out.trim();
console.log(`# ${machine}: ${uname}, ${new Date().toISOString().slice(0, 10)}\n`);
console.log("| What | Time |\n|---|---|");
for (const [what, time] of rows) console.log(`| ${what} | ${time} |`);
if (failures) process.exitCode = 1;
