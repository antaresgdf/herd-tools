// The editor's status bar as data: which fields a file shows, their text, and
// which of them fit the bar's width. The view (editor.js) draws them.

// LSP severities: 1 error, 2 warning, 3 information, 4 hint.
export const ERROR = 1;
export const WARNING = 2;

export function diagnosticCounts(diagnostics) {
  let errors = 0, warnings = 0;
  for (const d of diagnostics) {
    if (d.severity === ERROR) errors++;
    else if (d.severity === WARNING) warnings++;
  }
  return { errors, warnings };
}

// diagnosticAt is the most severe diagnostic that starts on the line: an error
// is not hidden behind a warning listed before it. lspd gives every diagnostic
// a severity (a missing one is an error: lspd/src/normalize.mjs).
export function diagnosticAt(diagnostics, line) {
  let best = null;
  for (const d of diagnostics) {
    if (d.range.start.line !== line) continue;
    if (!best || d.severity < best.severity) best = d;
  }
  return best;
}

export function positionText({ line, character, selected }) {
  return `Ln ${line + 1}, Col ${character + 1}${selected ? ` (${selected} selected)` : ""}`;
}

export function indentText({ tabs, size }) {
  return tabs ? `Tab Size: ${size}` : `Spaces: ${size}`;
}

// The fields' priorities: when the bar is narrow, the highest number goes first.
const PRIORITY = { diagnostics: 1, lsp: 2, position: 3, language: 4, indent: 5, eol: 6 };

// statusFields lists the fixed fields of the bar, in their order on screen.
// The message under the cursor is not one: it takes the space that is left.
// A Markdown preview shows no cursor, indentation or line ending: they belong
// to the source. lsp is the language-server text, or null for none.
export function statusFields({ text, preview, cursor, settings, eol, language, lsp, diagnostics }) {
  const fields = [];
  if (text) {
    const { errors, warnings } = diagnosticCounts(diagnostics);
    fields.push({ id: "diagnostics", text: `${errors} ${warnings}`, errors, warnings });
  }
  if (text && !preview && cursor) fields.push({ id: "position", text: positionText(cursor) });
  if (text && !preview) {
    fields.push({ id: "indent", text: indentText(settings) });
    fields.push({ id: "eol", text: eol === "\r\n" ? "CRLF" : "LF" });
  }
  fields.push({ id: "language", text: language });
  if (text && lsp) fields.push({ id: "lsp", text: lsp });
  return fields.map((f) => ({ ...f, priority: PRIORITY[f.id] }));
}

// A field's width is guessed from its text; the diagnostics field also has two
// 12 px icons, their 3 px gaps, the 8 px gap between them and 2 px padding each side.
const EXTRA = { diagnostics: 2 * 12 + 2 * 3 + 8 + 2 * 2 };

export function fieldWidth(field, charWidth) {
  return field.text.length * charWidth + (EXTRA[field.id] ?? 0);
}

// fieldsRoom is the width the fixed fields have in a bar of the given width:
// the bar's padding on both sides goes, and so does the gap beside the message
// under the cursor, which is always there, even when empty.
export function fieldsRoom(width, { pad, gap }) {
  return width - 2 * pad - gap;
}

// fitFields keeps the fields that fit width, dropping the least important
// first, in their order on screen. A width not yet measured (null) keeps all.
export function fitFields(fields, width, { charWidth, gap }) {
  if (width === null) return fields;
  let left = width;
  const kept = new Set();
  for (const f of [...fields].sort((a, b) => a.priority - b.priority)) {
    const need = fieldWidth(f, charWidth) + (kept.size ? gap : 0);
    if (need > left) break;
    left -= need;
    kept.add(f.id);
  }
  return fields.filter((f) => kept.has(f.id));
}
