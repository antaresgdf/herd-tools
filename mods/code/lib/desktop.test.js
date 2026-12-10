import { test } from "node:test";
import assert from "node:assert/strict";
import { openCommand, revealLabel } from "./desktop.js";

test("openCommand uses open on macOS and xdg-open on Linux", () => {
  assert.deepEqual(openCommand("macos", "https://x.dev"), ["open", ["https://x.dev"]]);
  assert.deepEqual(openCommand("macos", "/a/b.txt", true), ["open", ["-R", "/a/b.txt"]]);
  assert.deepEqual(openCommand("linux", "https://x.dev"), ["xdg-open", ["https://x.dev"]]);
  assert.deepEqual(openCommand("linux", "/a/b.txt", true), ["xdg-open", ["/a"]]);
  assert.deepEqual(openCommand("linux", "/b.txt", true), ["xdg-open", ["/"]]);
  assert.equal(openCommand("windows", "x"), null);
});

test("revealLabel names the platform's file manager", () => {
  assert.equal(revealLabel("macos"), "Reveal in Finder");
  assert.equal(revealLabel("linux"), "Open Containing Folder");
});
