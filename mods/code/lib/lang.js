// What a file is: how the editor highlights it (a grammar EditorState
// knows), which LSP language id it has, and which viewer shows it.

// Grammars EditorState highlights (checked in the running app). TypeScript
// has none of its own: JavaScript's covers its syntax but types.
const GRAMMAR = {
  go: "go", py: "python", pyi: "python", rs: "rust",
  js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "javascript",
  ts: "javascript", tsx: "javascript", mts: "javascript", cts: "javascript",
  json: "json", jsonc: "json", json5: "json", jsonl: "json",
  yaml: "yaml", yml: "yaml", toml: "toml",
  sh: "bash", bash: "bash", zsh: "bash", ksh: "bash",
  css: "css", scss: "css", less: "css",
  html: "html", htm: "html", vue: "html", svelte: "html", xml: "html", svg: "html",
  sql: "sql", diff: "diff", patch: "diff",
  java: "java", kt: "java", kts: "java",
  c: "c", h: "c", cc: "c", cpp: "c", cxx: "c", hpp: "c",
  proto: "proto", mk: "make",
  md: "markdown", markdown: "markdown", mdx: "markdown",
};

const NAMES = {
  makefile: "make", gnumakefile: "make", dockerfile: "bash", ".bashrc": "bash", ".zshrc": "bash",
  ".profile": "bash", ".env": "bash", "go.mod": "go", "go.sum": "text", "go.work": "go",
};

const LSP = {
  go: "go", py: "python", pyi: "python",
  ts: "typescript", mts: "typescript", cts: "typescript", tsx: "typescriptreact",
  js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "javascriptreact",
  json: "json", jsonc: "jsonc", css: "css", scss: "scss", less: "less", html: "html", htm: "html",
  yaml: "yaml", yml: "yaml", sh: "shellscript", bash: "shellscript", zsh: "shellscript",
};

const IMAGE = new Set(["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "svg"]);
const MARKDOWN = new Set(["md", "markdown", "mdx"]);

export function basename(path) {
  return path.slice(path.lastIndexOf("/") + 1);
}

export function extension(path) {
  const name = basename(path);
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
}

// languageOf answers {grammar, lsp, viewer, label}: viewer is "image",
// "markdown" or "text" (a binary file is found by reading it, not by name).
export function languageOf(path) {
  const name = basename(path).toLowerCase();
  const ext = extension(path);
  const grammar = NAMES[name] ?? GRAMMAR[ext] ?? "text";
  const lsp = name === "go.mod" || name === "go.work" ? null : LSP[ext] ?? null;
  const viewer = IMAGE.has(ext) ? "image" : MARKDOWN.has(ext) ? "markdown" : "text";
  return { grammar, lsp, viewer, label: labelOf(ext, grammar) };
}

// A Markdown file shows as a preview or as its source, and opens as a preview;
// every other file has only its source.
export function initialMode(viewer) {
  return viewer === "markdown" ? "preview" : "source";
}

// toggledMode is the mode ⇧⌘V, the toolbar toggle or the context menu switches to.
export function toggledMode(viewer, mode) {
  if (viewer !== "markdown") return mode;
  return mode === "preview" ? "source" : "preview";
}

const LABELS = {
  ts: "TypeScript", tsx: "TypeScript JSX", mts: "TypeScript", cts: "TypeScript", js: "JavaScript", mjs: "JavaScript",
  cjs: "JavaScript", jsx: "JavaScript JSX", go: "Go", py: "Python", rs: "Rust", json: "JSON", jsonc: "JSON with Comments",
  yaml: "YAML", yml: "YAML", toml: "TOML", md: "Markdown", sh: "Shell", bash: "Shell", zsh: "Shell", css: "CSS",
  scss: "SCSS", less: "Less", html: "HTML", sql: "SQL", java: "Java", kt: "Kotlin", c: "C", h: "C", cpp: "C++",
  proto: "Protocol Buffers", diff: "Diff",
};

function labelOf(ext, grammar) {
  return LABELS[ext] ?? (grammar === "text" ? "Plain Text" : grammar[0].toUpperCase() + grammar.slice(1));
}
