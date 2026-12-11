import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { changelogNotes, distProblem, readPin, releaseModule, releaseURL } from "./release.mjs";
import { RELEASE } from "../shared/release.js";

test("release.js names the GitHub release of the version and the SHA-256 of its SHA256SUMS", () => {
  const text = releaseModule("1.2.3", "ab".repeat(32));
  assert.deepEqual(readPin(text), { version: "1.2.3", url: "https://github.com/antaresgdf/herdr-tools/releases/download/v1.2.3", sums: "ab".repeat(32) });
  assert.equal(releaseURL("1.2.3"), "https://github.com/antaresgdf/herdr-tools/releases/download/v1.2.3");
});

test("the mods' release.js is one make release wrote", () => {
  assert.match(RELEASE.version, /^\d+\.\d+\.\d+$/);
  assert.equal(RELEASE.url, releaseURL(RELEASE.version));
  assert.match(RELEASE.sums, /^[0-9a-f]{64}$/);
});

test("publish needs all four archives of the version and SHA256SUMS", () => {
  const all = ["darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"].map((p) => `herdr-tools-1.0.0-${p}.tar.gz`);
  assert.equal(distProblem("1.0.0", [...all, "SHA256SUMS"]), null);
  assert.match(distProblem("1.0.0", all.slice(1).concat("SHA256SUMS")), /lacks herdr-tools-1\.0\.0-darwin-arm64/);
  assert.match(distProblem("1.0.0", all), /no SHA256SUMS/);
});

test("the release notes are the version's CHANGELOG section, up to the next section or link list", () => {
  const text = "# Changelog\n\n## [Unreleased]\n\n- next\n\n## [1.1.0] - 2026-12-11\n\n### Added\n\n- a\n\n## [1.0.0] - 2026-12-01\n\n- b\n\n[1.1.0]: https://x/1.1.0\n";
  assert.equal(changelogNotes(text, "1.1.0"), "### Added\n\n- a");
  assert.equal(changelogNotes(text, "1.0.0"), "- b");
  assert.equal(changelogNotes(text, "1.0"), null);
  assert.equal(changelogNotes(text, "2.0.0"), null);
  assert.equal(changelogNotes("## [3.0.0]\n\n## [2.0.0]\n- c\n", "3.0.0"), null);
});

test("CHANGELOG.md has notes for the release the mods name", () => {
  const text = readFileSync(new URL("../CHANGELOG.md", import.meta.url), "utf8");
  assert.ok(changelogNotes(text, RELEASE.version), `CHANGELOG.md lacks a section for ${RELEASE.version}`);
});
