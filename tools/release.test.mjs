import { test } from "node:test";
import assert from "node:assert/strict";
import { distProblem, readPin, releaseModule, releaseURL } from "./release.mjs";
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
