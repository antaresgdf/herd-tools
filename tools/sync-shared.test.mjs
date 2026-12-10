import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { checkShared, copies, header, loadManifest, ROOT, sharedNames, stale } from "./sync-shared.mjs";

const manifest = { mods: { a: ["ui.js", "clone/herdr.js"], b: ["ui.js"] } };
const read = (source) => `// ${source}\n`;

test("copies names each copy after its source's basename and marks where it comes from", () => {
  assert.deepEqual(copies(manifest, read), [
    { target: "mods/a/ui.js", source: "ui.js", text: `${header("ui.js")}// ui.js\n` },
    { target: "mods/a/herdr.js", source: "clone/herdr.js", text: `${header("clone/herdr.js")}// clone/herdr.js\n` },
    { target: "mods/b/ui.js", source: "ui.js", text: `${header("ui.js")}// ui.js\n` },
  ]);
});

test("copies refuses two sources with one name in a mod", () => {
  assert.throws(() => copies({ mods: { a: ["ui.js", "clone/ui.js"] } }, read), /shared\/ui\.js and shared\/clone\/ui\.js have the same name/);
});

test("stale names missing and changed copies only", () => {
  const expected = copies(manifest, read);
  const current = { "mods/a/ui.js": expected[0].text, "mods/b/ui.js": "edited by hand" };
  assert.deepEqual(stale(expected, (t) => current[t] ?? null), ["mods/a/herdr.js", "mods/b/ui.js"]);
});

test("sharedNames lists what a mod gets from shared/", () => {
  assert.deepEqual(sharedNames(manifest, "a"), ["ui.js", "herdr.js"]);
  assert.deepEqual(sharedNames(manifest, "none"), []);
});

test("every copy in the repo matches its source", () => {
  assert.deepEqual(checkShared(), []);
});

// A mod folder must work when copied as it is: every relative import of a
// mod's module names a file in that folder.
test("every relative import in mods/ resolves inside its mod", () => {
  const missing = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else if (entry.name.endsWith(".js")) {
        const src = readFileSync(path, "utf8");
        for (const [, spec] of src.matchAll(/\bfrom\s*["'](\.{1,2}\/[^"']+)["']/g)) {
          if (!existsSync(join(dirname(path), spec))) missing.push(`${relative(ROOT, path)} -> ${spec}`);
        }
      }
    }
  };
  walk(join(ROOT, "mods"));
  assert.deepEqual(missing, []);
});

test("the manifest names mods and shared files that exist", () => {
  const m = loadManifest();
  for (const [mod, sources] of Object.entries(m.mods)) {
    assert.ok(existsSync(join(ROOT, "mods", mod, "mod.json")), `mods/${mod} is not a mod`);
    for (const source of sources) assert.ok(existsSync(join(ROOT, "shared", source)), `shared/${source} is missing`);
  }
});
