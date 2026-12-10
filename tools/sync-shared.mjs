// Copies the modules in shared/ into the mods that import them.
//
//   node tools/sync-shared.mjs write   write every copy shared/manifest.json lists
//   node tools/sync-shared.mjs check   exit 1 when a copy is missing or differs
//
// Herdr loads a mod only from its own folder, so each mod gets its own copy,
// named as the source's basename, with a first line that says where it comes
// from. The copies are committed: a mod folder works when copied as it is.
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

export const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");

export const header = (source) =>
  `// Generated from shared/${source} by tools/sync-shared.mjs: edit that file, then run make sync-shared.\n`;

// copies returns [{target, source, text}] for every copy the manifest lists.
// target is relative to the repo root; read(source) gives a shared file's text.
export function copies(manifest, read) {
  const out = [];
  for (const [mod, sources] of Object.entries(manifest.mods)) {
    const seen = new Map();
    for (const source of sources) {
      const name = basename(source);
      if (seen.has(name)) throw new Error(`${mod}: shared/${seen.get(name)} and shared/${source} have the same name`);
      seen.set(name, source);
      out.push({ target: `mods/${mod}/${name}`, source, text: header(source) + read(source) });
    }
  }
  return out;
}

// sharedNames lists the file names a mod gets from shared/.
export const sharedNames = (manifest, mod) => (manifest.mods[mod] ?? []).map((source) => basename(source));

// stale lists the targets whose text is missing or differs; current(target)
// gives a target's text or null.
export const stale = (expected, current) => expected.filter(({ target, text }) => current(target) !== text).map(({ target }) => target);

export const loadManifest = (root = ROOT) => JSON.parse(readFileSync(join(root, "shared", "manifest.json"), "utf8"));

const readShared = (root) => (source) => readFileSync(join(root, "shared", source), "utf8");
const readTarget = (root) => (target) => (existsSync(join(root, target)) ? readFileSync(join(root, target), "utf8") : null);

// writeShared writes the copies that differ and returns their targets.
export function writeShared(root = ROOT) {
  const expected = copies(loadManifest(root), readShared(root));
  const changed = stale(expected, readTarget(root));
  for (const { target, text } of expected.filter((c) => changed.includes(c.target))) {
    writeFileSync(join(root, target), text);
  }
  return changed;
}

export function checkShared(root = ROOT) {
  return stale(copies(loadManifest(root), readShared(root)), readTarget(root));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const cmd = process.argv[2];
  if (cmd === "write") {
    for (const target of writeShared()) console.log(`wrote ${target}`);
    process.exit(0);
  }
  if (cmd === "check") {
    const out = checkShared();
    for (const target of out) console.error(`${target}: differs from shared/; run make sync-shared`);
    process.exit(out.length ? 1 : 0);
  }
  console.error("usage: node tools/sync-shared.mjs write|check");
  process.exit(2);
}
