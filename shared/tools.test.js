import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { API, NOT_FOUND, apiProblem, lastLine, toolCommand } from "./tools.js";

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

test("the CLIs run with ~/.local/bin first in PATH, where a Mac without git gets herdr-tools' git", () => {
  const home = mkdtempSync(join(tmpdir(), "herdr-tools-home-"));
  const bin = join(home, "data", "current", "bin");
  mkdirSync(bin, { recursive: true });
  writeFileSync(join(bin, "herdr-tools"), "#!/bin/sh\n", { mode: 0o755 });
  writeFileSync(join(bin, "ws"), '#!/bin/sh\nprintf "%s" "$PATH"\n', { mode: 0o755 });
  mkdirSync(join(home, ".local", "bin"), { recursive: true });
  symlinkSync(join(bin, "herdr-tools"), join(home, ".local", "bin", "herdr-tools"));
  const [cmd, argv] = toolCommand("ws", []);
  const ran = spawnSync(cmd, argv, { env: { PATH: "/usr/bin:/bin", HOME: home }, encoding: "utf8" });
  assert.equal(ran.stdout, `${home}/.local/bin:/usr/bin:/bin`);
});

test("a run on another machine says that nobody sits there; one here does not", () => {
  const home = mkdtempSync(join(tmpdir(), "herdr-unattended-"));
  const bin = join(home, ".local/share/herdr-tools/versions/1.2.3/bin");
  mkdirSync(bin, { recursive: true });
  mkdirSync(join(home, ".local", "bin"), { recursive: true });
  for (const name of ["ws", "herdr-tools"]) writeFileSync(join(bin, name), '#!/bin/sh\nprintf %s "$WS_UNATTENDED"\n', { mode: 0o755 });
  symlinkSync(join(bin, "herdr-tools"), join(home, ".local", "bin", "herdr-tools"));
  const ran = (pin) => {
    const [cmd, argv] = toolCommand("ws", ["pull"], pin);
    return spawnSync(cmd, argv, { env: { PATH: "/usr/bin:/bin", HOME: home }, encoding: "utf8" }).stdout;
  };
  assert.equal(ran({ version: "1.2.3", mark: false }), "1");
  assert.equal(ran(null), "");
});

test("apiProblem accepts the API these mods need and says when an install sets the rest right", () => {
  const ok = { code: 0, stdout: JSON.stringify({ version: "0.2.0", api: API }), stderr: "" };
  assert.equal(apiProblem("ws", null, ok), null);
  const missing = apiProblem("ws", "vps", { code: NOT_FOUND, stdout: "", stderr: "" });
  assert.equal(missing.install, true);
  assert.match(missing.message, /not installed on vps/);
  const other = apiProblem("ws", null, { code: 0, stdout: JSON.stringify({ version: "0.1.0", api: API + 1 }), stderr: "" });
  assert.equal(other.install, true);
  assert.match(other.message, new RegExp(`offers API ${API + 1}, these mods need ${API}`));
  const failed = apiProblem("ws", null, { code: 2, stdout: "", stderr: "ws: unknown command \"version\"\n" });
  assert.equal(failed.install, false, "a CLI that runs and fails is not fixed by installing it again");
  assert.match(failed.message, /unknown command/);
  assert.equal(apiProblem("ws", null, { code: 0, stdout: "ws dev", stderr: "" }).install, true);
});

test("lastLine is the last line a failed run printed", () => {
  assert.equal(lastLine({ code: 1, stdout: "", stderr: "a\nherdr-tools: no archive\n" }), "herdr-tools: no archive");
  assert.equal(lastLine({ code: 7, stdout: "", stderr: "" }), "exit code 7");
});
