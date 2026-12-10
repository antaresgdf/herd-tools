// Turns LSP results into the shapes of PROTOCOL.md: paths instead of URIs,
// one Location shape, one Symbol shape, one WorkspaceEdit shape, markdown hovers.
import { fileURLToPath, pathToFileURL } from 'node:url';

export function pathToUri(filePath) {
  return pathToFileURL(filePath).href;
}

/** File path of a `file:` URI, or null for any other scheme. */
export function uriToPath(uri) {
  if (typeof uri !== 'string' || !uri.startsWith('file:')) return null;
  return fileURLToPath(uri);
}

function range(r) {
  return {
    start: { line: r.start.line, character: r.start.character },
    end: { line: r.end.line, character: r.end.character },
  };
}

/** Location | Location[] | LocationLink[] | null → Location[] (non-file URIs dropped). */
export function locations(result) {
  if (result == null) return [];
  const list = Array.isArray(result) ? result : [result];
  const out = [];
  for (const item of list) {
    const isLink = 'targetUri' in item;
    const filePath = uriToPath(isLink ? item.targetUri : item.uri);
    if (filePath === null) continue;
    out.push({ path: filePath, range: range(isLink ? item.targetSelectionRange : item.range) });
  }
  return out;
}

/** DocumentSymbol[] | SymbolInformation[] | WorkspaceSymbol[] | null → Symbol[]. */
export function symbols(result, documentPath) {
  if (result == null) return [];
  const out = [];
  for (const item of result) {
    const symbol = 'location' in item ? symbolInformation(item) : documentSymbol(item, documentPath);
    if (symbol !== null) out.push(symbol);
  }
  return out;
}

function documentSymbol(item, documentPath) {
  const symbol = {
    name: item.name,
    kind: item.kind,
    path: documentPath,
    range: range(item.range),
    selectionRange: range(item.selectionRange),
  };
  if (item.detail) symbol.detail = item.detail;
  if (item.children?.length) symbol.children = item.children.map((child) => documentSymbol(child, documentPath));
  return symbol;
}

function symbolInformation(item) {
  const filePath = uriToPath(item.location.uri);
  if (filePath === null) return null;
  const r = range(item.location.range);
  const symbol = { name: item.name, kind: item.kind, path: filePath, range: r, selectionRange: range(r) };
  if (item.containerName) symbol.container = item.containerName;
  return symbol;
}

/**
 * WorkspaceEdit → {changes: [{path, edits: [{range, newText}]}]}.
 * `documentChanges` wins over `changes`, as in the LSP spec. Entries keep the
 * order of `documentChanges`: a path may come again, and its later edits
 * apply to the text the earlier ones produced. The client advertises no
 * resource operations, so a server sending one is an error.
 */
export function workspaceEdit(edit) {
  const entry = (uri, edits) => {
    const filePath = uriToPath(uri);
    if (filePath === null) throw new Error(`edit touches a non-file URI: ${uri}`);
    return { path: filePath, edits: textEdits(edits) };
  };
  if (edit?.documentChanges) {
    return {
      changes: edit.documentChanges.map((change) => {
        if ('kind' in change) throw new Error(`edit needs an unsupported resource operation: ${change.kind}`);
        return entry(change.textDocument.uri, change.edits);
      }),
    };
  }
  return { changes: Object.entries(edit?.changes ?? {}).map(([uri, edits]) => entry(uri, edits)) };
}

/** TextEdit[] (also AnnotatedTextEdit) | null → [{range, newText}]. */
export function textEdits(edits) {
  return (edits ?? []).map((e) => ({ range: range(e.range), newText: e.newText }));
}

/** A Command or CodeAction → the protocol's code action item. */
export function codeActionItem(id, action) {
  const item = { id, title: action.title };
  if (typeof action.command === 'string') return item; // a bare Command
  if (action.kind) item.kind = action.kind;
  if (action.isPreferred) item.isPreferred = true;
  if (action.disabled) item.disabled = { reason: action.disabled.reason };
  return item;
}

/** Whether two ranges share a position (touching ends count). */
export function rangesIntersect(a, b) {
  return comparePositions(a.start, b.end) <= 0 && comparePositions(b.start, a.end) <= 0;
}

function comparePositions(a, b) {
  return a.line - b.line || a.character - b.character;
}

/** Hover → {markdown} or null. */
export function hover(result) {
  if (result == null) return null;
  const parts = (Array.isArray(result.contents) ? result.contents : [result.contents])
    .map(markdownOf)
    .filter((text) => text.trim() !== '');
  return parts.length ? { markdown: parts.join('\n\n---\n\n') } : null;
}

function markdownOf(content) {
  if (typeof content === 'string') return content;
  if ('kind' in content) return content.kind === 'markdown' ? content.value : escapeMarkdown(content.value);
  return `\`\`\`${content.language}\n${content.value}\n\`\`\``;
}

function escapeMarkdown(text) {
  return text.replace(/[\\`*_{}[\]()#+\-.!|<>~]/g, '\\$&');
}

const SEVERITY_ERROR = 1;

/** publishDiagnostics params → {path, items} or null for a non-file URI. */
export function diagnostics(params) {
  const filePath = uriToPath(params.uri);
  if (filePath === null) return null;
  const items = params.diagnostics.map((d) => {
    // LSP leaves a missing severity to the client; this client reads it as an error.
    const item = { range: range(d.range), severity: d.severity ?? SEVERITY_ERROR, message: d.message };
    if (d.source !== undefined) item.source = d.source;
    if (d.code !== undefined) item.code = d.code;
    return item;
  });
  return { path: filePath, items };
}
