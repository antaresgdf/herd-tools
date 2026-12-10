import { test } from "node:test";
import assert from "node:assert/strict";
import * as text from "./lib/text.js";
import { matchScore, scorePath, rank, parseLocation } from "./lib/fuzzy.js";
import { sortEntries, rows, parseStatus, Decorations, naturalCompare } from "./lib/tree.js";
import { rgArgs, parseRg } from "./lib/search.js";
import * as history from "./lib/history.js";
import { languageOf } from "./lib/lang.js";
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
