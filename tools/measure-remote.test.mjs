// tools/measure-remote.mjs with an hc of the test's own in PATH.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const TOOL = fileURLToPath(new URL("./measure-remote.mjs", import.meta.url));

// measure runs the tool; fail is a shell pattern of the commands hc refuses.
function measure(fail) {
  const bin = mkdtempSync(join(tmpdir(), "herdr-measure-"));
  writeFileSync(join(bin, "hc"), `#!/bin/sh
in=
while [ "$1" != -- ]; do [ "$1" != -i ] || in=1; shift; done; shift
[ -z "$in" ] || cat > /dev/null
case "$*" in ${fail}) echo "connection lost" >&2; exit 1 ;; esac
case "$1" in mktemp) echo /tmp/x ;; uname) echo Linux ;; esac
`);
  chmodSync(join(bin, "hc"), 0o755);
  return spawnSync(process.execPath, [TOOL, "vps", "/srv/repo"], { encoding: "utf8", input: "", env: { PATH: `${bin}:${dirname(process.execPath)}:/usr/bin:/bin` } });
}

test("a run that failed is not timed: the table says so, and the exit code", () => {
  const r = measure("cat\\ *|git*");
  assert.equal(r.status, 1, r.stderr);
  assert.match(r.stdout, /\| read a 1 MB file \(`cat`\) \| 5 of 5 failed: connection lost \|/);
  assert.match(r.stdout, /`git status` in \/srv\/repo \| 5 of 5 failed: connection lost \|/);
  assert.match(r.stdout, /`hc exec -- true` \| \d+\.\d\d s \(min .*, n=10\) \|/);
});

test("what a measurement needs first failing leaves it out, with the reason", () => {
  const r = measure("touch*");
  assert.equal(r.status, 1);
  assert.match(r.stdout, /not measured: touch on vps failed: connection lost/);
  assert.doesNotMatch(r.stdout, /stat 10 files/);
});

test("a machine that answers everything is measured with exit code 0", () => {
  const r = measure("nothing");
  assert.equal(r.status, 0, r.stdout + r.stderr);
  assert.doesNotMatch(r.stdout, /failed/);
});
