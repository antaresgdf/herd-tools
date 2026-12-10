// install.sh against a fake dist folder: which archive it picks, what it
// checks, and what it runs.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { currentPlatform, ROOT } from "./dist.mjs";

const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");

function fakeDist() {
  const base = mkdtempSync(join(tmpdir(), "herdr-install-"));
  const { os, arch } = currentPlatform();
  const top = `herdr-tools-9.9.9-${os}-${arch}`;
  const stage = join(base, "stage", top, "bin");
  mkdirSync(stage, { recursive: true });
  const record = join(base, "ran.txt");
  writeFileSync(join(stage, "herdr-tools"), `#!/bin/sh\nprintf '%s\\n' "$@" > '${record}'\n`);
  chmodSync(join(stage, "herdr-tools"), 0o755);
  const dist = join(base, "dist");
  mkdirSync(dist);
  execFileSync("tar", ["-czf", join(dist, `${top}.tar.gz`), "-C", join(base, "stage"), top]);
  writeFileSync(join(dist, "herdr-tools-lsp-node-1.tar.gz"), "not this one");
  const sums = [`${top}.tar.gz`, "herdr-tools-lsp-node-1.tar.gz"].map((n) => `${sha(join(dist, n))}  ${n}\n`).join("");
  writeFileSync(join(dist, "SHA256SUMS"), sums);
  return { base, dist, top, record };
}

function install(base, args, extraEnv = {}) {
  return spawnSync("sh", [join(ROOT, "install.sh"), ...args], {
    env: { PATH: "/usr/bin:/bin:/usr/sbin:/sbin", HOME: join(base, "home"), ...extraEnv },
    encoding: "utf8",
  });
}

test("install.sh picks this computer's archive, checks it and runs its herdr-tools install", () => {
  const { base, dist, top, record } = fakeDist();
  const r = install(base, [dist]);
  assert.equal(r.status, 0, r.stderr);
  const args = readFileSync(record, "utf8").trim().split("\n");
  assert.equal(args[0], "install");
  assert.equal(args[1], "-from");
  assert.match(args[2], new RegExp(`/home/.local/share/herdr-tools/staging/install-[^/]+/${top}$`));
  assert.deepEqual(args.slice(3), ["-source", execFileSync("sh", ["-c", `cd '${dist}' && pwd -P`], { encoding: "utf8" }).trim()]);
  assert.ok(!existsSync(args[2]), "the unpacked folder is cleaned up");
});

test("install.sh refuses an archive that does not match SHA256SUMS", () => {
  const { base, dist, top, record } = fakeDist();
  writeFileSync(join(dist, "SHA256SUMS"), `${"0".repeat(64)}  ${top}.tar.gz\n`);
  const r = install(base, [dist]);
  assert.equal(r.status, 1);
  assert.match(r.stderr, /SHA-256 is/);
  assert.ok(!existsSync(record), "nothing ran");
});

test("install.sh checks SHA256SUMS itself when given its SHA-256", () => {
  const { base, dist, record } = fakeDist();
  assert.equal(install(base, [dist, "f".repeat(64)]).status, 1);
  assert.ok(!existsSync(record), "nothing ran");
  assert.equal(install(base, [dist, sha(join(dist, "SHA256SUMS"))]).status, 0);
});

test("install.sh refuses plain http and a missing folder", () => {
  const { base } = fakeDist();
  assert.match(install(base, ["http://example.com/x"]).stderr, /refusing plain http/);
  assert.match(install(base, [join(base, "nowhere")]).stderr, /is not a folder/);
});

test("install.sh checks an ssh signature of SHA256SUMS against the signers it is given", () => {
  const { base, dist, record } = fakeDist();
  const key = join(base, "key");
  execFileSync("ssh-keygen", ["-q", "-t", "ed25519", "-N", "", "-C", "herdr-tools", "-f", key]);
  const signers = join(base, "allowed_signers");
  writeFileSync(signers, `herdr-tools ${readFileSync(`${key}.pub`, "utf8").split(" ").slice(0, 2).join(" ")}\n`);
  const env = { HERDR_TOOLS_SIGNERS: signers };
  assert.match(install(base, [dist], env).stderr, /has no SHA256SUMS\.sig/, "a signer given and no signature: refused");
  execFileSync("ssh-keygen", ["-Y", "sign", "-f", key, "-n", "herdr-tools", join(dist, "SHA256SUMS")], { stdio: "ignore" });
  const good = install(base, [dist], env);
  assert.equal(good.status, 0, good.stderr);
  assert.ok(existsSync(record));
  const other = join(base, "other");
  execFileSync("ssh-keygen", ["-q", "-t", "ed25519", "-N", "", "-C", "x", "-f", other]);
  writeFileSync(signers, `herdr-tools ${readFileSync(`${other}.pub`, "utf8").split(" ").slice(0, 2).join(" ")}\n`);
  assert.match(install(base, [dist], env).stderr, /not a good signature/, "signed by another key: refused");
});
