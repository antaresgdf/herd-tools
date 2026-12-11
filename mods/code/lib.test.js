import { test } from "node:test";
import assert from "node:assert/strict";
import * as text from "./lib/text.js";
import { matchScore, scorePath, rank, parseLocation } from "./lib/fuzzy.js";
import { sortEntries, rows, parseStatus, Decorations, naturalCompare } from "./lib/tree.js";
import { rgArgs, parseRg } from "./lib/search.js";
import * as history from "./lib/history.js";
import { languageOf, initialMode, toggledMode } from "./lib/lang.js";
import { diagnosticCounts, diagnosticAt, statusFields, fieldsRoom, fitFields, fieldWidth } from "./lib/status.js";
import { splitParts, previewParts, imageTarget, appearanceOf, diagramKey, svgSize, fitWidth, pruneIndex, CACHE_DAYS, diagramArgs, columnWidth, zoomLimits, zoomBy, clampPan, zoomAround, diagramFiles, pngArgs, sharpRegion, regionFile, cacheFile, staleRegions, MAX_ZOOM, BACKDROP_PX, RASTER_PX, PAGE_WIDTH } from "./lib/diagrams.js";
import { parse as parseEc, globToRegExp, resolve as resolveEc } from "./lib/editorconfig.js";
import { fromBase64, imageSize, formatSize } from "./lib/bytes.js";
import { relative, ancestors, resolve, validName } from "./lib/paths.js";

test("positions round-trip through offsets in UTF-16", () => {
  const s = "ab\n😀x\n\nend";
  const starts = text.lineStarts(s);
  assert.deepEqual(starts, [0, 3, 7, 8]);
  assert.deepEqual(text.offsetToPos(starts, 5), { line: 1, character: 2 });
  assert.equal(text.posToOffset(starts, { line: 1, character: 2 }, s.length), 5);
  assert.equal(text.posToOffset(starts, { line: 1, character: 99 }, s.length), 6, "clamps to the line's end");
  assert.equal(text.posToOffset(starts, { line: 9, character: 0 }, s.length), s.length);
  assert.deepEqual(text.offsetToPos(starts, s.length), { line: 3, character: 3 });
});

test("fromDisk and toDisk keep a file's line endings and BOM", () => {
  const raw = "﻿a\r\nb\r\n";
  const { text: t, format } = text.fromDisk(raw);
  assert.equal(t, "a\nb\n");
  assert.deepEqual(format, { bom: true, eol: "\r\n" });
  assert.equal(text.toDisk(t, format), raw);
  assert.equal(text.toDisk("a  \nb", { bom: false, eol: "\n" }, { trimTrailingWhitespace: true, insertFinalNewline: true }), "a\nb\n");
  assert.equal(text.toDisk("a\n\n", { bom: false, eol: "\n" }, { insertFinalNewline: false }), "a");
  assert.equal(text.fromDisk("x\ny").format.eol, "\n");
});

test("utf8Length detects text that was not UTF-8", () => {
  assert.equal(text.utf8Length("aé😀"), 1 + 2 + 4);
  assert.equal(text.utf8ToUtf16("é😀x", 6), 3, "after é (2 bytes) and 😀 (4 bytes)");
});

test("detectIndent finds tabs and the common step", () => {
  assert.deepEqual(text.detectIndent("a\n\tb\n\t\tc\n"), { tabs: true, size: 4 });
  assert.deepEqual(text.detectIndent("a\n    b\n        c\n    d\n"), { tabs: false, size: 4 });
  assert.deepEqual(text.detectIndent("a\n  b\n    c\n"), { tabs: false, size: 2 });
  assert.deepEqual(text.detectIndent("no indent"), { tabs: false, size: 4 });
});

test("wordAt and findAll", () => {
  assert.deepEqual(text.wordAt("foo.barBaz(1)", 6), { start: 4, end: 10 });
  assert.equal(text.wordAt("a + b", 2), null);
  assert.deepEqual(text.findAll("Foo foo food", "foo"), [{ start: 0, end: 3 }, { start: 4, end: 7 }, { start: 8, end: 11 }]);
  assert.deepEqual(text.findAll("Foo foo food", "foo", { caseSensitive: true, wholeWord: true }), [{ start: 4, end: 7 }]);
  assert.deepEqual(text.findAll("a1 b22", "\\d+", { regex: true }), [{ start: 1, end: 2 }, { start: 4, end: 6 }]);
  assert.equal(text.findAll("x", "(", { regex: true }), null, "a broken regex reports null");
  assert.notEqual(text.hash("a"), text.hash("b"));
});

test("fuzzy prefers word starts, runs and the file name", () => {
  assert.equal(matchScore("xyz", "abc"), null);
  assert.deepEqual(matchScore("fb", "fooBar").positions, [0, 3]);
  const a = scorePath("main", "cmd/server/main.go");
  const b = scorePath("main", "domain/maintenance/x.go");
  assert.ok(a.score > b.score);
  const ranked = rank("uc", ["src/util/core.js", "src/userController.ts", "docs/unicode.md"], (s) => s);
  assert.equal(ranked[0].item, "src/userController.ts");
  assert.deepEqual(parseLocation("main.go:12:3"), { query: "main.go", line: 12, column: 3 });
  assert.deepEqual(parseLocation("main.go"), { query: "main.go", line: null, column: null });
});

test("tree rows sort folders first, naturally, and compact single-folder chains", () => {
  assert.ok(naturalCompare("file2", "file10") < 0);
  const listings = new Map([
    ["", sortEntries([{ name: "b.txt", dir: false }, { name: "src", dir: true }, { name: ".git", dir: true }, { name: "A.md", dir: false }])],
    ["src", [{ name: "main", dir: true }]],
    ["src/main", [{ name: "java", dir: true }, { name: "x.txt", dir: false }]],
    ["src/main/java", []],
  ]);
  const shown = rows(listings, new Set(["src", "src/main"]));
  assert.deepEqual(shown.map((r) => [r.name, r.path, r.depth]), [
    ["src/main", "src/main", 0],
    ["java", "src/main/java", 1],
    ["x.txt", "src/main/x.txt", 1],
    ["A.md", "A.md", 0],
    ["b.txt", "b.txt", 0],
  ]);
  assert.equal(shown[0].head, "src");
  assert.equal(rows(listings, new Set(["src", "src/main"]), { compact: false }).length, 6);
});

test("git status decorates files and their folders; ignored paths", () => {
  const out = " M src/a.go\0?? new.txt\0R  b2.go\0b.go\0UU c.go\0!! node_modules/\0!! x.log\0";
  const status = parseStatus(out);
  assert.deepEqual([...status.changes], [["src/a.go", "M"], ["new.txt", "A"], ["b2.go", "R"], ["c.go", "U"]]);
  const d = new Decorations();
  d.addRepo("repo", status);
  assert.equal(d.status("repo/src/a.go", false), "M");
  assert.equal(d.status("repo/src", true), "M");
  assert.equal(d.status("repo", true), "U", "a conflict outweighs a change");
  assert.ok(d.ignored("repo/node_modules/x/y.js"));
  assert.ok(d.ignored("repo/x.log"));
  assert.ok(!d.ignored("repo/src/a.go"));
});

test("ripgrep arguments and JSON output", () => {
  const args = rgArgs({ query: "-foo", include: "src/**", exclude: "*.test.js, !dist" });
  assert.deepEqual(args.slice(-3), ["--", "-foo", "."]);
  assert.ok(args.includes("--fixed-strings"));
  assert.deepEqual(args.filter((a, i) => args[i - 1] === "--glob"), ["!.git", "src/**", "!*.test.js", "!dist"]);
  const line = JSON.stringify({ type: "match", data: { path: { text: "./a/é.go" }, lines: { text: "é foo foo\n" }, line_number: 3, submatches: [{ start: 3, end: 6 }, { start: 7, end: 10 }] } });
  const r = parseRg(`{"type":"begin","data":{}}\n${line}\n{"type":"summary","data":{}}\n`);
  assert.equal(r.total, 2);
  assert.deepEqual(r.files[0], { path: "a/é.go", matches: [{ line: 2, text: "é foo foo", ranges: [{ start: 2, end: 5 }, { start: 6, end: 9 }] }] });
});

test("history: back and forward", () => {
  let h = history.empty();
  h = history.record(h, { path: "a", line: 1 });
  h = history.record(h, { path: "b", line: 10 });
  let r = history.back(h, { path: "c", line: 5 });
  assert.deepEqual(r.to, { path: "b", line: 10 });
  r = history.forward(r.state, r.to);
  assert.deepEqual(r.to, { path: "c", line: 5 });
  assert.equal(history.back(history.empty(), null).to, null);
});

test("languages and viewers", () => {
  assert.deepEqual(languageOf("/x/App.tsx"), { grammar: "javascript", lsp: "typescriptreact", viewer: "text", label: "TypeScript JSX" });
  assert.equal(languageOf("/x/Makefile").grammar, "make");
  assert.equal(languageOf("/x/logo.PNG").viewer, "image");
  assert.equal(languageOf("/x/README.md").viewer, "markdown");
  assert.equal(languageOf("/x/go.mod").lsp, null);
  assert.equal(languageOf("/x/data.bin").grammar, "text");
});

test("a Markdown file opens as a preview and toggles to its source and back; others stay source", () => {
  assert.equal(initialMode("markdown"), "preview");
  assert.equal(toggledMode("markdown", "preview"), "source");
  assert.equal(toggledMode("markdown", "source"), "preview");
  assert.equal(initialMode("text"), "source");
  assert.equal(toggledMode("text", "source"), "source");
  assert.equal(toggledMode("image", "source"), "source");
});

test("editorconfig: globs, sections and root", () => {
  assert.ok(globToRegExp("*.{js,ts}").test("src/a.ts"));
  assert.ok(!globToRegExp("/src/*.js").test("lib/src/a.js"));
  assert.ok(globToRegExp("lib/**.js").test("lib/a/b.js"));
  assert.ok(globToRegExp("file{1..3}.txt").test("file2.txt"));
  assert.equal(parseEc("root = true\n[*]\nindent_style = tab").root, true);
  const files = [
    { dir: "/p/sub", text: "[*.go]\nindent_size = 8\n" },
    { dir: "/p", text: "root = true\n[*]\nindent_style = space\nindent_size = 2\nend_of_line = crlf\ninsert_final_newline = true\n" },
    { dir: "/", text: "[*]\nindent_style = tab\n" },
  ];
  assert.deepEqual(resolveEc("/p/sub/a.go", files), { tabs: false, size: 8, eol: "\r\n", insertFinalNewline: true, trimTrailingWhitespace: false });
});

test("bytes: base64, image sizes, sizes for people", () => {
  assert.deepEqual([...fromBase64("aGk=\n")], [104, 105]);
  const png = new Uint8Array(24);
  png.set([0x89, 0x50, 0x4e, 0x47], 0);
  png.set([0, 0, 1, 0, 0, 0, 0, 64], 16);
  assert.deepEqual(imageSize(png), { width: 256, height: 64 });
  assert.deepEqual(imageSize(new Uint8Array([0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 10, 0, 20, 0])), { width: 10, height: 20 });
  assert.equal(imageSize(new Uint8Array([1, 2, 3])), null);
  assert.equal(formatSize(1536), "1.5 KB");
});

test("paths", () => {
  assert.equal(relative("/a/b", "/a/b/c/d"), "c/d");
  assert.equal(relative("/a/b", "/a/bc"), null);
  assert.deepEqual(ancestors("/a/b/c.txt", "/a"), ["/a/b", "/a"]);
  assert.equal(resolve("/a/b", "../c/./d.md"), "/a/c/d.md");
  assert.ok(validName("dir/new.go"));
  assert.ok(!validName("../x") && !validName("a//b") && !validName(""));
});

import { diffLines, unified } from "./lib/diff.js";

test("diff: line operations and unified hunks", () => {
  assert.deepEqual(diffLines(["a", "b", "c"], ["a", "x", "c"]).map((o) => o.op + o.line), [" a", "-b", "+x", " c"]);
  assert.deepEqual(diffLines([], ["a"]).map((o) => o.op + o.line), ["+a"]);
  assert.equal(unified("same", "same"), "");
  const before = Array.from({ length: 20 }, (_, i) => `l${i + 1}`).join("\n");
  const after = before.replace("l10", "L10").replace("l20", "L20");
  assert.equal(unified(before, after, { from: "disk", to: "editor" }), [
    "--- disk", "+++ editor",
    "@@ -7,7 +7,7 @@", " l7", " l8", " l9", "-l10", "+L10", " l11", " l12", " l13",
    "@@ -17,4 +17,4 @@", " l17", " l18", " l19", "-l20", "+L20",
  ].join("\n"));
});

import * as requests from "./lib/requests.js";

test("requests: a queue keeps every request in order, for its copy, once", () => {
  let q = requests.post([], { pane: "a", edits: 1 }, 1000);
  q = requests.post(q, { pane: "b", edits: 2 }, 1001);
  q = requests.post(q, { pane: "a", edits: 3 }, 1002);
  const handled = new Set();
  assert.deepEqual(requests.take(q, (r) => r.pane === "a", handled).map((r) => r.edits), [1, 3]);
  assert.deepEqual(requests.take(q, (r) => r.pane === "a", handled), [], "handled requests are not taken again");
  assert.deepEqual(requests.take(q, (r) => r.pane === "b", new Set()).map((r) => r.edits), [2]);
  const later = requests.post(q, { pane: "c" }, 1000 + 61000);
  assert.deepEqual(later.map((r) => r.pane), ["c"], "requests older than a minute go");
  assert.ok(requests.fresh({ at: 1000 }, 20000) && !requests.fresh({ at: 1000 }, 40000));
});

const diag = (line, severity, message = "") => ({ range: { start: { line, character: 0 } }, severity, message });

test("status: counts and the most severe diagnostic of a line", () => {
  const list = [diag(1, 2, "warn"), diag(1, 1, "err"), diag(2, 3, "info"), diag(3, 4, "hint"), diag(3, 2, "warn 3"), diag(3, 1, "err 3")];
  assert.deepEqual(diagnosticCounts(list), { errors: 2, warnings: 2 });
  assert.equal(diagnosticAt(list, 1).message, "err", "an error is not hidden behind a warning listed first");
  assert.equal(diagnosticAt(list, 2).message, "info");
  assert.equal(diagnosticAt(list, 3).message, "err 3");
  assert.equal(diagnosticAt(list, 9), null);
});

const base = {
  text: true, preview: false, cursor: { line: 4, character: 1, selected: 3 }, settings: { tabs: false, size: 2 },
  eol: "\r\n", language: "Markdown", lsp: "LSP: none", diagnostics: [diag(0, 1)],
};

test("status: a text file shows every field; a preview shows no source fields", () => {
  const all = statusFields(base);
  assert.deepEqual(all.map((f) => f.id), ["diagnostics", "position", "indent", "eol", "language", "lsp"]);
  assert.equal(all.find((f) => f.id === "position").text, "Ln 5, Col 2 (3 selected)");
  assert.equal(all.find((f) => f.id === "indent").text, "Spaces: 2");
  assert.equal(all.find((f) => f.id === "eol").text, "CRLF");
  assert.deepEqual(statusFields({ ...base, preview: true }).map((f) => f.id), ["diagnostics", "language", "lsp"]);
  assert.deepEqual(statusFields({ ...base, cursor: null, lsp: null }).map((f) => f.id), ["diagnostics", "indent", "eol", "language"]);
  assert.deepEqual(statusFields({ ...base, text: false }).map((f) => f.id), ["language"], "an image or a message shows its language only");
  assert.equal(statusFields({ ...base, settings: { tabs: true, size: 4 } }).find((f) => f.id === "indent").text, "Tab Size: 4");
});

test("status: a narrow bar drops the least important fields first and keeps the order", () => {
  const fields = statusFields(base);
  const opts = { charWidth: 6, gap: 10 };
  assert.equal(fitFields(fields, null, opts), fields, "an unmeasured bar keeps all");
  const total = fields.reduce((w, f) => w + fieldWidth(f, 6), 0) + 10 * (fields.length - 1);
  assert.equal(fitFields(fields, total, opts).length, fields.length);
  assert.deepEqual(fitFields(fields, total - 1, opts).map((f) => f.id), ["diagnostics", "position", "indent", "language", "lsp"], "EOL goes first");
  const three = fieldWidth(fields[0], 6) + fieldWidth(fields[5], 6) + fieldWidth(fields[1], 6) + 20;
  assert.deepEqual(fitFields(fields, three, opts).map((f) => f.id), ["diagnostics", "position", "lsp"]);
  assert.deepEqual(fitFields(fields, 0, opts), []);
});

test("status: the fields' room leaves out the bar's padding and the gap beside the message", () => {
  const fields = statusFields(base);
  const opts = { charWidth: 6, gap: 10 };
  const total = fields.reduce((w, f) => w + fieldWidth(f, 6), 0) + 10 * (fields.length - 1);
  assert.equal(fieldsRoom(total + 2 * 12 + 10, { pad: 12, gap: 10 }), total);
  assert.equal(fitFields(fields, fieldsRoom(total + 2 * 12 + 10, { pad: 12, gap: 10 }), opts).length, fields.length);
  assert.equal(fitFields(fields, fieldsRoom(total + 2 * 12, { pad: 12, gap: 10 }), opts).length, fields.length - 1,
    "a bar without room for the message's gap drops a field");
});

test("diagrams: a mermaid fence becomes a diagram between the Markdown around it", () => {
  const md = "# Title\n\nBefore.\n\n```mermaid\nflowchart LR\n  A-->B\n```\n\nAfter.\n";
  assert.deepEqual(splitParts(md).parts, [
    { kind: "markdown", text: "# Title\n\nBefore.\n" },
    { kind: "diagram", source: "flowchart LR\n  A-->B" },
    { kind: "markdown", text: "\nAfter.\n" },
  ]);
  assert.deepEqual(splitParts("~~~ Mermaid title\ngraph TD\n~~~\r\n").parts, [{ kind: "diagram", source: "graph TD" }], "tildes, case, an info string, CRLF");
  assert.deepEqual(splitParts("  ```mermaid\n  graph TD\n    A\n  ```").parts, [{ kind: "diagram", source: "graph TD\n  A" }], "the fence's indent leaves its lines");
});

test("diagrams: code, a longer fence, a quote and an open fence stay Markdown", () => {
  const nested = "````markdown\n```mermaid\ngraph TD\n```\n````";
  assert.deepEqual(splitParts(nested).parts, [{ kind: "markdown", text: nested }], "a mermaid fence inside another code block is code");
  const longer = "````mermaid\ngraph TD\n```\nstill\n````";
  assert.deepEqual(splitParts(longer).parts, [{ kind: "diagram", source: "graph TD\n```\nstill" }], "a shorter fence does not close a longer one");
  for (const md of ["> ```mermaid\n> graph TD\n> ```", "```mermaid\ngraph TD\n", "    ```mermaid\n    graph TD\n    ```", "```js\nx\n```", "``` mermaid`x\ny\n```"]) {
    assert.ok(splitParts(md).parts.every((p) => p.kind === "markdown"), md);
  }
});

test("diagrams: link definitions reach every Markdown part, footnotes and code do not", () => {
  const md = "See [docs][d].\n\n```mermaid\ngraph TD\n```\n\nAgain [docs][d].\n\n[d]: https://x.test\n[^1]: a note\n\n```\n[c]: in code\n```";
  assert.deepEqual(splitParts(md).definitions, ["[d]: https://x.test"]);
  const parts = previewParts(md);
  assert.equal(parts.length, 3);
  assert.ok(parts[0].text.endsWith("\n\n[d]: https://x.test"));
  assert.ok(!parts[2].text.includes("[c]: in code\n\n[d]"), "definitions go after the part, once");
  const plain = "Text [x][y]\n\n[y]: /z";
  assert.deepEqual(previewParts(plain), [{ kind: "markdown", text: plain }], "without diagrams the document is one part, as it is");
});

test("images: a line of nothing but images becomes image parts between the Markdown", () => {
  const md = "Intro.\n\n![Window](shots/window.png)\n![a](<with space.png> \"title\")  ![b](/abs/b.svg 'b')\n\nAfter.";
  assert.deepEqual(splitParts(md).parts, [
    { kind: "markdown", text: "Intro.\n" },
    { kind: "image", src: "shots/window.png", alt: "Window" },
    { kind: "image", src: "with space.png", alt: "a" },
    { kind: "image", src: "/abs/b.svg", alt: "b" },
    { kind: "markdown", text: "\nAfter." },
  ]);
});

test("images: an image in text, a quote, a list, a link or code stays Markdown", () => {
  for (const md of ["See ![x](x.png) here", "> ![x](x.png)", "- ![x](x.png)", "[![x](x.png)](https://x.test)", "```\n![x](x.png)\n```", "    ![x](x.png)", "![x][ref]"]) {
    assert.ok(splitParts(md).parts.every((p) => p.kind === "markdown"), md);
  }
});

test("images: definitions reach the Markdown parts around an image", () => {
  const md = "See [d][d].\n\n![x](x.png)\n\n[d]: https://x.test";
  const parts = previewParts(md);
  assert.equal(parts.length, 3);
  assert.ok(parts[0].text.endsWith("\n\n[d]: https://x.test"));
});

test("images: a src is a path from the document's folder or a web address", () => {
  assert.deepEqual(imageTarget("shots/a%20b.png", "/docs/plans"), { path: "/docs/plans/shots/a b.png" });
  assert.deepEqual(imageTarget("../x.png?raw=1#top", "/docs/plans"), { path: "/docs/x.png" });
  assert.deepEqual(imageTarget("/abs/x.png", "/docs"), { path: "/abs/x.png" });
  assert.deepEqual(imageTarget("file:///abs/x.png", "/docs"), { path: "/abs/x.png" });
  assert.deepEqual(imageTarget("100%.png", "/d"), { path: "/d/100%.png" }, "a stray % is part of the name");
  assert.deepEqual(imageTarget("https://x.test/a.png", "/d"), { url: "https://x.test/a.png" });
});

test("diagrams: the look follows the background, the key the source and look", () => {
  assert.equal(appearanceOf("#1d1f21"), "dark");
  assert.equal(appearanceOf("#ffffff"), "light");
  assert.equal(appearanceOf("#F8FAFCff"), "light", "an alpha byte is ignored");
  assert.throws(() => appearanceOf("red"));
  assert.equal(appearanceOf("#111"), "dark", "a user theme's #rgb");
  assert.equal(appearanceOf("#fffa"), "light", "#rgba");
  const k = diagramKey("graph TD", "dark");
  assert.match(k, /^[0-9a-z]+-[0-9a-z]+-dark$/);
  assert.equal(k, diagramKey("graph TD", "dark"));
  assert.notEqual(k, diagramKey("graph TD", "light"));
  assert.notEqual(k, diagramKey("graph LR", "dark"));
});

test("diagrams: an SVG's size comes from its viewBox and fits the width", () => {
  assert.deepEqual(svgSize('<svg id="m" width="100%" viewBox="-20 -17 408 466" role="x"><g/></svg>'), { width: 408, height: 466 });
  assert.deepEqual(svgSize("<?xml version='1.0'?><svg viewBox='0,0,10.5,4'>"), { width: 10.5, height: 4 });
  assert.equal(svgSize('<svg width="10" height="10">'), null);
  assert.equal(svgSize('<svg viewBox="0 0 0 5">'), null);
  assert.deepEqual(fitWidth({ width: 400, height: 200 }, 200), { width: 200, height: 100 });
  assert.deepEqual(fitWidth({ width: 400, height: 200 }, 900), { width: 400, height: 200 }, "never larger than it is");
});

test("diagrams: the cache drops what was unused for its days and keeps files it does not know", () => {
  const day = 86_400_000, now = 100 * day;
  const { keep, remove } = pruneIndex({ "a.svg": now - day, "b.svg": now - (CACHE_DAYS + 1) * day, "gone.svg": now }, ["a.svg", "b.svg", "new.svg"], now);
  assert.deepEqual(remove, ["b.svg"]);
  assert.deepEqual(keep, { "a.svg": now - day, "new.svg": now });
});

test("diagrams: the source follows --, so front matter is not read as a flag; the file is named", () => {
  const source = "---\ntitle: Flow\n---\nflowchart LR\n  A-->B";
  assert.deepEqual(diagramArgs("dark", source, { out: "/c/k.svg" }), ["diagram", "-appearance", "dark", "-out", "/c/k.svg", "--", source]);
  assert.deepEqual(diagramArgs("light", source, { out: "/c/k.browser.svg", browser: true }).slice(0, 4), ["diagram", "-appearance", "light", "-browser"]);
});

test("preview width: a page is a centered column of at most PAGE_WIDTH, full is the pane", () => {
  assert.equal(columnWidth("page", 1600), PAGE_WIDTH);
  assert.equal(columnWidth("page", 600), 600);
  assert.equal(columnWidth("full", 1600), 1600);
  assert.equal(columnWidth("page", null), PAGE_WIDTH, "before the pane is measured");
  assert.equal(columnWidth("full", null), null);
  assert.throws(() => columnWidth("wide", 100));
});

test("full screen zoom: fit, never larger than 100% to fit, steps within bounds up to MAX_ZOOM", () => {
  const big = { width: 2423, height: 7671 }, box = { width: 1600, height: 900 };
  assert.deepEqual(zoomLimits(big, box), { fit: 900 / 7671, max: MAX_ZOOM });
  assert.deepEqual(zoomLimits({ width: 400, height: 300 }, box), { fit: 1, max: MAX_ZOOM }, "a small diagram fits at 100%, not larger");
  assert.equal(zoomBy(0.5, 1, MAX_ZOOM), 0.625);
  assert.equal(zoomBy(7.9, 1, MAX_ZOOM), MAX_ZOOM, "capped at max");
  assert.equal(zoomBy(0.11, -1, MAX_ZOOM), 0.1, "floored at 10%");
});

test("full screen: the backdrop serves until the zoom needs more, then the part on screen is drawn sharp", () => {
  const view = { x: -50, y: -20, width: 2400, height: 7600 }, box = { width: 1600, height: 900 };
  const perUnit = BACKDROP_PX / 7600; // device px per unit of the backdrop
  assert.equal(sharpRegion({ x: 0, y: 0 }, perUnit / 2, box, view), null, "the backdrop is sharp enough");
  const s = 2, pan = { x: -1000, y: -3000 };
  const r = sharpRegion(pan, s, box, view);
  assert.deepEqual(r.region, { x: -50 + 500, y: -20 + 1500, width: 800, height: 450 }, "the part on screen, in viewBox units");
  assert.deepEqual(r.px, { width: 3200, height: 1800 }, "drawn at the zoom for a Retina screen");
  const edge = sharpRegion({ x: 100, y: -100 }, 2, box, view);
  assert.equal(edge.region.x, view.x, "clamped to the diagram where the screen shows past it");
  const huge = sharpRegion({ x: 0, y: 0 }, 2, { width: 3000, height: 900 }, view);
  assert.ok(huge.px.width <= RASTER_PX && huge.px.height <= RASTER_PX, "within the PNG limit");
  assert.equal(sharpRegion({ x: 5000, y: 0 }, 2, box, view), null, "nothing on screen");
});

test("full screen: PNG arguments, file names and the cache's files", () => {
  assert.deepEqual(pngArgs("dark", "graph TD", { out: "/c/k.view.png", max: 4096 }), ["diagram", "-appearance", "dark", "-png", "-max", "4096", "-out", "/c/k.view.png", "--", "graph TD"]);
  assert.deepEqual(pngArgs("light", "graph TD", { out: "/c/r.png", region: { x: 1.23456, y: -2, width: 300, height: 100.5 }, px: { width: 600, height: 201 } }).slice(3, 8),
    ["-png", "-region", "1.235,-2,300,100.5", "-px", "600x201"]);
  assert.deepEqual(Object.values(diagramFiles("k")), ["k.svg", "k.html", "k.view.png", "k.view.json"]);
  assert.equal(regionFile("k", 36 * 36, 3), "k.region-100-3.png");
  assert.notEqual(regionFile("k", 1, 1), regionFile("k", 2, 1), "a new view never reuses a name Herdr keeps an image for");
  assert.ok(cacheFile("k.view.json") && cacheFile("k.region-1.png") && cacheFile("k.svg"));
  assert.ok(!cacheFile("index.json") && !cacheFile("notes.txt"));
});

test("diagrams: definitions go before a fence left open, not into its code", () => {
  const md = "Intro [d][d].\n\n```mermaid\ngraph TD\n```\n\n[d]: https://x.test\n\n```mermaid\ngraph LR\n  A-->";
  const parts = previewParts(md);
  const last = parts.at(-1).text;
  assert.ok(last.indexOf("[d]: https://x.test", last.indexOf("\n\n[d]")) < last.indexOf("```mermaid\ngraph LR"), last);
  assert.ok(last.endsWith("```mermaid\ngraph LR\n  A-->"), "the open block keeps only its own lines");
});

test("full screen pan: a small diagram stays centered, a large one leaves no gap at an edge", () => {
  const box = { width: 1000, height: 600 };
  assert.deepEqual(clampPan({ x: 50, y: -40 }, { width: 400, height: 200 }, box), { x: 300, y: 200 });
  assert.deepEqual(clampPan({ x: 100, y: -5000 }, { width: 2000, height: 3000 }, box), { x: 0, y: -2400 });
  assert.deepEqual(clampPan({ x: -300, y: -200 }, { width: 2000, height: 3000 }, box), { x: -300, y: -200 });
});

test("full screen zoom keeps the point under the pointer in place", () => {
  const pan = { x: -100, y: -50 }, point = { x: 300, y: 200 };
  const next = zoomAround(pan, 0.5, 1, point);
  // The diagram point under the pointer: (point - pan) / scale, the same before and after.
  assert.deepEqual({ x: (point.x - pan.x) / 0.5, y: (point.y - pan.y) / 0.5 }, { x: (point.x - next.x) / 1, y: (point.y - next.y) / 1 });
});

test("diagrams: a key's files are the preview's SVG and the browser's page", () => {
  assert.deepEqual(diagramFiles("abc-1-dark"), { svg: "abc-1-dark.svg", page: "abc-1-dark.html", backdrop: "abc-1-dark.view.png", view: "abc-1-dark.view.json" });
});

test("full screen: only the regions of views that ended long ago are stale", () => {
  const now = 10_000_000, hour = 3_600_000;
  const files = [regionFile("k", now - 2 * hour, 1), regionFile("k", now - 60_000, 2), regionFile("other", now - 2 * hour, 1), "k.svg", "k.region-zz.png"];
  assert.deepEqual(staleRegions(files, "k", now, hour), [files[0], "k.region-zz.png"]);
});
