// Find in Files with ripgrep: the command line and its --json output.
import { utf8ToUtf16 } from "./text.js";

export const MAX_MATCHES = 5000;
const MAX_PER_FILE = 500;

// globs splits "src/**, !*.test.js" into ripgrep --glob arguments; a "!"
// entry, and every entry of exclude, excludes.
function globs(include, exclude) {
  const list = (s) => (s ?? "").split(",").map((g) => g.trim()).filter(Boolean);
  const out = [];
  for (const g of list(include)) out.push("--glob", g);
  for (const g of list(exclude)) out.push("--glob", g.startsWith("!") ? g : `!${g}`);
  return out;
}

// rgArgs is the ripgrep argument list for a search in root. Search follows
// .gitignore, includes dotfiles, and skips .git, as VS Code's search does.
export function rgArgs({ query, caseSensitive = false, wholeWord = false, regex = false, include = "", exclude = "" }) {
  return [
    "--json", "--hidden", "--glob", "!.git",
    caseSensitive ? "--case-sensitive" : "--ignore-case",
    ...(wholeWord ? ["--word-regexp"] : []),
    ...(regex ? [] : ["--fixed-strings"]),
    "--max-count", String(MAX_PER_FILE), "--max-columns", "1000", "--max-filesize", "4M",
    ...globs(include, exclude),
    "--", query, ".",
  ];
}

// parseRg reads ripgrep --json output (one JSON object per line) into files
// with their matches: {path (relative), matches: [{line (0-based), text,
// ranges: [{start, end}] (UTF-16, in text)}]}. Stops at MAX_MATCHES.
export function parseRg(stdout) {
  const files = [], byPath = new Map();
  let total = 0, truncated = false;
  for (const line of stdout.split("\n")) {
    if (!line.startsWith("{")) continue;
    let msg;
    try { msg = JSON.parse(line); } catch { continue; }
    if (msg.type !== "match") continue;
    if (total >= MAX_MATCHES) { truncated = true; break; }
    const d = msg.data;
    const path = (d.path.text ?? "").replace(/^\.\//, "");
    const text = (d.lines.text ?? "").replace(/\r?\n$/, "");
    let file = byPath.get(path);
    if (!file) { file = { path, matches: [] }; byPath.set(path, file); files.push(file); }
    file.matches.push({
      line: d.line_number - 1,
      text,
      ranges: d.submatches.map((s) => ({ start: utf8ToUtf16(text, s.start), end: utf8ToUtf16(text, s.end) })),
    });
    total += d.submatches.length || 1;
  }
  return { files, total, truncated };
}

// filesArgs lists files for Quick Open: what Git doesn't ignore, dotfiles
// included, .git skipped.
export const filesArgs = ["--files", "--hidden", "--glob", "!.git"];
