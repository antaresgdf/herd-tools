// Pins the mods to a release and publishes it on GitHub.
//
//   node tools/release.mjs pin       shared/release.js names dist/ (make release)
//   node tools/release.mjs publish   the GitHub release of dist/ (make publish)
//
// The mods install the release shared/release.js names, and only when its
// SHA256SUMS has the SHA-256 written there. So the files people review when
// they add the layout fix the bytes of the programs they get, and publish
// uploads only the dist/ those files name.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { PLATFORMS, ROOT } from "./dist.mjs";
import { writeShared } from "./sync-shared.mjs";

export const REPO = "antaresgdf/herdr-tools";
const DIST = join(ROOT, "dist");
const PIN = join(ROOT, "shared", "release.js");
const CHANGELOG = join(ROOT, "CHANGELOG.md");

export const releaseURL = (version) => `https://github.com/${REPO}/releases/download/v${version}`;

/** The text of shared/release.js for a release. */
export function releaseModule(version, sums) {
  const release = { version, url: releaseURL(version), sums };
  return `// The herdr-tools release these mods run, written by make release: the mods
// install it where the CLIs are missing or offer another API (env.js), from
// url, and only when SHA256SUMS there has the SHA-256 sums.
export const RELEASE = Object.freeze(${JSON.stringify(release, null, 2)});
`;
}

/** The release.js values the text holds. */
export function readPin(text) {
  const m = /RELEASE = Object\.freeze\(([\s\S]*?)\);/.exec(text);
  if (!m) throw new Error("shared/release.js holds no RELEASE");
  return JSON.parse(m[1]);
}

/** The problem with dist/ for a release of version, or null. names: dist's files. */
export function distProblem(version, names) {
  const missing = PLATFORMS.map((p) => `herdr-tools-${version}-${p.os}-${p.arch}.tar.gz`).filter((n) => !names.includes(n));
  if (missing.length) return `dist/ lacks ${missing.join(", ")}: run make dist`;
  if (!names.includes("SHA256SUMS")) return "dist/ has no SHA256SUMS: run make dist";
  return null;
}

/** The notes of version in CHANGELOG.md's text: its "## [version]" section without the heading, or null. */
export function changelogNotes(text, version) {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => l.startsWith(`## [${version}]`));
  if (start < 0) return null;
  const end = lines.findIndex((l, i) => i > start && (l.startsWith("## ") || /^\[[^\]]+\]: /.test(l)));
  const body = lines.slice(start + 1, end < 0 ? lines.length : end).join("\n").trim();
  return body || null;
}

/** The release notes of version from CHANGELOG.md; throws when it has none. */
function notes(v) {
  const text = changelogNotes(readFileSync(CHANGELOG, "utf8"), v);
  if (!text) throw new Error(`CHANGELOG.md has no notes for ${v}: add a "## [${v}]" section`);
  return text;
}

const sha256 = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");
const version = () => readFileSync(join(ROOT, "VERSION"), "utf8").trim();

function pin() {
  const v = version();
  notes(v);
  const problem = distProblem(v, readdirSync(DIST));
  if (problem) throw new Error(problem);
  writeFileSync(PIN, releaseModule(v, sha256(join(DIST, "SHA256SUMS"))));
  for (const target of writeShared()) console.log(`wrote ${target}`);
  console.log(`release: the mods name herdr-tools ${v}. Commit and push them, then make publish.`);
}

function publish() {
  const v = version();
  const body = notes(v);
  const names = readdirSync(DIST);
  const problem = distProblem(v, names);
  if (problem) throw new Error(problem);
  const pinned = readPin(readFileSync(PIN, "utf8"));
  if (pinned.version !== v || pinned.sums !== sha256(join(DIST, "SHA256SUMS"))) {
    throw new Error("shared/release.js does not name this dist/: run make release, commit, then make publish");
  }
  const git = (...args) => execFileSync("git", args, { cwd: ROOT, encoding: "utf8" }).trim();
  if (git("status", "--porcelain")) throw new Error("commit everything first: the release's tag goes on this commit");
  const head = git("rev-parse", "HEAD");
  if (git("rev-parse", "@{upstream}") !== head) throw new Error("push this commit first: the gallery and the tag must see it");
  const files = names.filter((n) => n.endsWith(".tar.gz") || n === "SHA256SUMS").map((n) => join(DIST, n));
  execFileSync("gh", ["release", "create", `v${v}`, "--repo", REPO, "--target", head, "--title", `herdr-tools ${v}`,
    "--notes", `${body}\n\nThe programs of herdr-tools ${v}. The mods install them: add the layout as its README says.`, ...files], { stdio: "inherit" });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const cmd = process.argv[2];
  const run = { pin, publish }[cmd];
  if (!run) {
    console.error("usage: node tools/release.mjs pin|publish");
    process.exit(2);
  }
  try {
    run();
  } catch (e) {
    console.error(`release: ${e.message}`);
    process.exit(1);
  }
}
