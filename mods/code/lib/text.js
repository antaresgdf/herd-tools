// Text as an editor sees it: lines, positions, line endings, BOM, indentation.
// Positions are {line, character}, zero-based, characters in UTF-16 code
// units: the unit of JavaScript strings, EditorState offsets and LSP.

const BOM = "﻿";

// lineStarts lists the offset where each line starts. Lines end at "\n";
// text given to it is already normalized to "\n" (see fromDisk).
export function lineStarts(text) {
  const starts = [0];
  for (let i = text.indexOf("\n"); i !== -1; i = text.indexOf("\n", i + 1)) starts.push(i + 1);
  return starts;
}

export function offsetToPos(starts, offset) {
  let lo = 0, hi = starts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (starts[mid] <= offset) lo = mid; else hi = mid - 1;
  }
  return { line: lo, character: offset - starts[lo] };
}

// posToOffset clamps a position to the text: past the last line is the end,
// past a line's end is that line's end.
export function posToOffset(starts, pos, length) {
  if (pos.line >= starts.length) return length;
  if (pos.line < 0) return 0;
  const start = starts[pos.line];
  const end = pos.line + 1 < starts.length ? starts[pos.line + 1] - 1 : length;
  return Math.min(start + Math.max(0, pos.character), end);
}

// fromDisk splits a file's text into what the editor shows ("\n" lines, no
// BOM) and the format to restore on save.
export function fromDisk(raw) {
  const bom = raw.startsWith(BOM);
  const body = bom ? raw.slice(1) : raw;
  const crlf = (body.match(/\r\n/g) ?? []).length;
  const lf = (body.match(/\n/g) ?? []).length - crlf;
  const eol = crlf > lf ? "\r\n" : "\n";
  return { text: body.replace(/\r\n/g, "\n"), format: { bom, eol } };
}

// toDisk turns editor text back into file text in the file's format, with
// the .editorconfig rules that apply on save.
export function toDisk(text, { bom, eol }, { trimTrailingWhitespace = false, insertFinalNewline = null } = {}) {
  let out = text;
  if (trimTrailingWhitespace) out = out.replace(/[ \t]+$/gm, "");
  if (insertFinalNewline === true && out.length && !out.endsWith("\n")) out += "\n";
  if (insertFinalNewline === false) out = out.replace(/\n+$/, "");
  if (eol === "\r\n") out = out.replace(/\n/g, "\r\n");
  return (bom ? BOM : "") + out;
}

// utf8Length is the size of text in UTF-8 bytes. A file whose byte size
// differs from the UTF-8 size of its decoded text was not valid UTF-8.
export function utf8Length(text) {
  let n = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c < 0x80) n += 1;
    else if (c < 0x800) n += 2;
    else if (c >= 0xd800 && c <= 0xdbff && i + 1 < text.length) {
      const d = text.charCodeAt(i + 1);
      if (d >= 0xdc00 && d <= 0xdfff) { n += 4; i++; } else n += 3;
    } else n += 3;
  }
  return n;
}

// utf8ToUtf16 converts a byte offset inside line (UTF-8, as ripgrep reports
// it) to a UTF-16 offset.
export function utf8ToUtf16(line, bytes) {
  let b = 0, i = 0;
  while (i < line.length && b < bytes) {
    const c = line.charCodeAt(i);
    if (c < 0x80) b += 1;
    else if (c < 0x800) b += 2;
    else if (c >= 0xd800 && c <= 0xdbff) { b += 4; i++; }
    else b += 3;
    i++;
  }
  return i;
}

// detectIndent guesses a file's indentation from its lines, as VS Code's
// guessIndentation does in spirit: tabs if most indented lines start with a
// tab (shown 4 wide, as VS Code's default tab size); else the most common
// step between consecutive indented lines.
export function detectIndent(text, fallback = { tabs: false, size: 4 }) {
  let tabs = 0, spaces = 0, previous = 0;
  const steps = new Map();
  for (const line of text.split("\n", 5000)) {
    if (!line.trim()) continue;
    if (line[0] === "\t") { tabs++; previous = 0; continue; }
    const width = line.length - line.trimStart().length;
    if (width > 0 && line[width - 1] !== " ") { previous = 0; continue; }
    if (width > 0) spaces++;
    const step = Math.abs(width - previous);
    if (step >= 2 && step <= 8) steps.set(step, (steps.get(step) ?? 0) + 1);
    previous = width;
  }
  if (tabs > spaces) return { tabs: true, size: fallback.size };
  if (!spaces) return fallback;
  let best = fallback.size, count = 0;
  for (const [step, n] of steps) if (n > count || (n === count && step < best)) { best = step; count = n; }
  return { tabs: false, size: best };
}

const WORD = /[\p{L}\p{N}_$]/u;

// wordAt is the identifier around offset: [start, end), or null.
export function wordAt(text, offset) {
  let start = offset, end = offset;
  while (start > 0 && WORD.test(text[start - 1])) start--;
  while (end < text.length && WORD.test(text[end])) end++;
  return start === end ? null : { start, end };
}

// findAll lists [start, end) of each match of query in text.
export function findAll(text, query, { caseSensitive = false, wholeWord = false, regex = false } = {}) {
  if (!query) return [];
  let re;
  try {
    const source = regex ? query : query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    re = new RegExp(wholeWord ? `(?<![\\p{L}\\p{N}_$])(?:${source})(?![\\p{L}\\p{N}_$])` : source, `gu${caseSensitive ? "" : "i"}`);
  } catch {
    return null;
  }
  const out = [];
  for (const m of text.matchAll(re)) {
    if (m[0].length === 0) continue;
    out.push({ start: m.index, end: m.index + m[0].length });
    if (out.length >= 10000) break;
  }
  return out;
}

// hash is a 53-bit FNV-1a-style hash: identity of a text, not security.
export function hash(text) {
  let h1 = 0x811c9dc5, h2 = 0x01000193;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    h1 = Math.imul(h1 ^ c, 0x01000193);
    h2 = Math.imul(h2 ^ c, 0x5bd1e995);
  }
  return ((h2 >>> 0) & 0x1fffff) * 0x100000000 + (h1 >>> 0);
}
