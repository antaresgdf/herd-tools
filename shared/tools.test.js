import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { API, NOT_FOUND, apiProblem, notInstalledMessage, toolCommand } from "./tools.js";

test("toolCommand runs the CLI from herdr-tools' data folder with the machine's own shell", () => {
  const [cmd, argv] = toolCommand("ws", ["-C", "/w", "status"]);
  assert.equal(cmd, "sh");
  assert.equal(argv[0], "-c");
  assert.deepEqual(argv.slice(2), ["ws", "-C", "/w", "status"]);
});

// The real sh: macOS's /bin/sh (bash 3.2) exits 126, not 127, when exec finds no file.
test("the command finds the release through ~/.local/bin/herdr-tools, whatever XDG_DATA_HOME says", () => {
  const home = mkdtempSync(join(tmpdir(), "herdr-tools-home-"));
  const [cmd, argv] = toolCommand("ws", ["version"]);
  const env = { PATH: "/usr/bin:/bin", HOME: home, XDG_DATA_HOME: join(home, "not-where-it-is") };
  assert.equal(spawnSync(cmd, argv, { env }).status, NOT_FOUND, "no link: not installed");
  const bin = join(home, "elsewhere", "herdr-tools", "current", "bin");
  mkdirSync(bin, { recursive: true });
  writeFileSync(join(bin, "herdr-tools"), "#!/bin/sh\n", { mode: 0o755 });
  mkdirSync(join(home, ".local", "bin"), { recursive: true });
  symlinkSync(join(bin, "herdr-tools"), join(home, ".local", "bin", "herdr-tools"));
  assert.equal(spawnSync(cmd, argv, { env }).status, NOT_FOUND, "linked, but no ws beside it");
  writeFileSync(join(bin, "ws"), '#!/bin/sh\nprintf "%s|" "$@"\n', { mode: 0o755 });
  const ran = spawnSync(cmd, toolCommand("ws", ["a b", "$HOME"])[1], { env, encoding: "utf8" });
  assert.equal(ran.status, 0);
  assert.equal(ran.stdout, "a b|$HOME|");
});

test("apiProblem accepts the API these mods need and names every other answer", () => {
  const ok = { code: 0, stdout: JSON.stringify({ version: "0.2.0", api: API }), stderr: "" };
  assert.equal(apiProblem("ws", null, ok), null);
  assert.match(apiProblem("ws", "vps", { code: NOT_FOUND, stdout: "", stderr: "" }), /not installed on vps: run herdr-tools install -on vps/);
  assert.match(apiProblem("ws", null, { code: 0, stdout: JSON.stringify({ version: "0.1.0", api: API + 1 }), stderr: "" }), new RegExp(`offers API ${API + 1}, these mods need ${API}`));
  assert.match(apiProblem("ws", null, { code: 2, stdout: "", stderr: "ws: unknown command \"version\"\n" }), /unknown command/);
  assert.match(apiProblem("ws", null, { code: 0, stdout: "ws dev", stderr: "" }), /no JSON/);
});

test("notInstalledMessage says what to run here or for a machine", () => {
  assert.match(notInstalledMessage("rg", null), /install\.sh/);
  assert.match(notInstalledMessage("rg", "vps"), /herdr-tools install -on vps/);
});
