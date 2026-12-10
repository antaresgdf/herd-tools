// Keeps clones of shipped Herdr mods in step with Herdr.
//
//   node tools/vendor.mjs sync    copy each shipped mod (clones.json) into mods/<to>/,
//                                 pointing its "herdr" import at the clone's shim
//   node tools/vendor.mjs check   exit 1 when Herdr's shipped mods differ from the snapshots
//
// A clone is the shipped mod with one change per file: `from "herdr"` becomes
// `from "./herdr.js"` (shared/clone/herdr.js), and its own asset paths move to the
// clone, as mod.clone does. The snapshot records the hashes Herdr lists for
// the shipped files in installed.json, so a Herdr update is noticed.
//
// A fork ("fork": true in clones.json) is a clone we change. upstream/<to>/
// keeps the clone as it was made from the shipped mod we forked; sync merges
// what Herdr changed since into mods/<to>/ (a three-way merge, as git does).
// Like git, a conflict leaves markers in the fork's file and sync exits 1:
// resolve them, then make check. The snapshot moves on, so the next sync
// does not bring the same changes again.
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { drift } from "../mods/herdr-agents/drift.js";
import { loadManifest, ROOT, sharedNames, writeShared } from "./sync-shared.mjs";

const IMPORT = /\bfrom\s*(["'])herdr\1/g;
const OTHER_IMPORT = /\bimport\s*\(\s*["']herdr["']\s*\)|\brequire\s*\(\s*["']herdr["']\s*\)|\bimport\s*["']herdr["']/;

// skipped reports files Herdr writes into every mod for editors, and hidden ones.
export const skipped = (name) => name.split("/").some((part) => part.startsWith(".")) ||
  name.endsWith(".d.ts") || name === "jsconfig.json";

// The names of the files a clone gets next to the shipped ones from shared/
// (shared/manifest.json): the shim and what it imports. The shipped mod must
// not have them.
export const addedNames = (clone, manifest = loadManifest()) => sharedNames(manifest, clone.to);

// rewrite turns a shipped mod's files (name -> Buffer) into the clone's.
// added: the names the clone gets from shared/. It returns {files, errors};
// errors name what a clone can't be made of.
export function rewrite(files, clone, added) {
  const { from, to } = clone;
  const errors = [];
  const out = new Map();
  if (!files.has("main.js")) errors.push(`${from} has no main.js`);
  for (const [name, data] of files) {
    if (added.includes(name)) {
      errors.push(`${from}/${name} has the name of a clone file`);
      continue;
    }
    if (!name.endsWith(".js")) {
      out.set(name, data);
      continue;
    }
    let text = data.toString("utf8");
    if (OTHER_IMPORT.test(text)) errors.push(`${from}/${name} loads "herdr" in a way the clone can't redirect`);
    const imports = text.match(IMPORT)?.length ?? 0;
    if (imports > 1) errors.push(`${from}/${name} imports "herdr" ${imports} times; the clone expects one import`);
    const depth = name.split("/").length - 1;
    const shim = depth === 0 ? "./herdr.js" : `${"../".repeat(depth)}herdr.js`;
    text = text.replace(IMPORT, `from "${shim}"`).replaceAll(`mods/${from}/`, `mods/${to}/`);
    out.set(name, Buffer.from(text, "utf8"));
  }
  return { files: out, errors };
}

// cloneManifest is the clone's mod.json: the shipped one, plus where it came from.
export function cloneManifest(shipped, { from, version, installed }) {
  const manifest = shipped ? JSON.parse(shipped.toString("utf8")) : {};
  return { ...manifest, cloned_from: { name: from, version, files: installed ?? {} } };
}

// clonesModule is clones.js: shipped name -> clone name, for the shim.
export const clonesModule = (clones) =>
  `// Written by vendor.mjs from clones.json.\nexport default ${JSON.stringify(Object.fromEntries(clones.map((c) => [c.from, c.to])))};\n`;

// merge3 brings upstream's changes (base -> theirs) into ours, file by file
// (name -> Buffer), as git merges. A file changed on both sides goes to
// mergeText(ours, base, theirs), which returns {data, conflicts}; a conflict
// leaves git's markers in the file. A file removed on one side and changed on
// the other stays as ours is. It returns {files, conflicts}: conflicts name
// the files that need a person.
export function merge3(base, ours, theirs, mergeText) {
  const same = (a, b) => a === b || Boolean(a && b && a.equals(b));
  const files = new Map();
  const conflicts = [];
  for (const name of [...new Set([...base.keys(), ...ours.keys(), ...theirs.keys()])].sort()) {
    const b = base.get(name), o = ours.get(name), t = theirs.get(name);
    let out = o;
    if (same(o, b)) out = t;
    else if (same(o, t) || same(t, b)) out = o;
    else if (!o || !t) conflicts.push(`${name}: ${o ? "removed upstream, changed here" : "changed upstream, removed here"}; kept the fork's`);
    else {
      const merged = mergeText(o, b ?? Buffer.alloc(0), t);
      if (merged.conflicts > 0) conflicts.push(`${name}: ${merged.conflicts} conflicting change${merged.conflicts === 1 ? "" : "s"}, marked in the file`);
      out = merged.data;
    }
    if (out) files.set(name, out);
  }
  return { files, conflicts };
}

// gitMergeFile merges with `git merge-file`: {data, conflicts}.
export function gitMergeFile(ours, base, theirs) {
  const dir = mkdtempSync(join(tmpdir(), "herdr-fork-"));
  try {
    const paths = [["ours", ours], ["base", base], ["upstream", theirs]].map(([name, data]) => {
      writeFileSync(join(dir, name), data);
      return join(dir, name);
    });
    const r = spawnSync("git", ["merge-file", "-p", "-L", "fork", "-L", "snapshot", "-L", "upstream", ...paths]);
    if (r.error || r.status === null || r.status < 0 || r.status > 127) throw new Error(`git merge-file failed: ${r.error?.message ?? r.stderr}`);
    return { data: r.stdout, conflicts: r.status };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function readTree(dir) {
  const files = new Map();
  const walk = (d) => {
    for (const entry of readdirSync(d, { withFileTypes: true })) {
      const path = join(d, entry.name);
      const name = relative(dir, path).split(sep).join("/");
      if (skipped(name)) continue;
      if (entry.isDirectory()) walk(path);
      else files.set(name, readFileSync(path));
    }
  };
  walk(dir);
  return files;
}

function writeTree(dir, files) {
  rmSync(dir, { recursive: true, force: true });
  for (const [name, data] of files) {
    mkdirSync(dirname(join(dir, name)), { recursive: true });
    writeFileSync(join(dir, name), data);
  }
}

const appHome = () => process.env.HERDR_APP_HOME || join(homedir(), ".config", "herdr-app");
const here = dirname(fileURLToPath(import.meta.url));
const without = (tree, names) => new Map([...tree].filter(([name]) => !names.includes(name)));
const loadClones = () => JSON.parse(readFileSync(join(here, "clones.json"), "utf8")).clones;
const installedHashes = () => JSON.parse(readFileSync(join(appHome(), "installed.json"), "utf8"));

function herdrVersion() {
  const out = execFileSync("herdr-app", ["--version"], { encoding: "utf8" }).trim();
  return out.replace(/^herdr-app\s+/, "");
}

function sync() {
  const clones = loadClones();
  const installed = installedHashes();
  const version = herdrVersion();
  let failed = false;
  for (const clone of clones) {
    const src = join(appHome(), "mods", clone.from);
    if (!existsSync(src) || !statSync(src).isDirectory()) {
      console.error(`${clone.from}: not in ${join(appHome(), "mods")}; start Herdr once to write its shipped mods`);
      failed = true;
      continue;
    }
    const added = addedNames(clone);
    const { files, errors } = rewrite(readTree(src), clone, added);
    if (errors.length) {
      for (const e of errors) console.error(`${clone.to}: ${e}`);
      console.error(`${clone.to}: kept the previous snapshot`);
      failed = true;
      continue;
    }
    const manifest = cloneManifest(files.get("mod.json"), { from: clone.from, version, installed: installed[clone.from] });
    const made = new Map([...files].filter(([name]) => name !== "mod.json"));
    made.set("mod.json", Buffer.from(`${JSON.stringify(manifest, null, 2)}\n`));
    const dest = join(ROOT, "mods", clone.to);
    // The files from shared/ are not the clone's: writeShared puts them back.
    const before = existsSync(dest) ? without(readTree(dest), added) : new Map();
    let after = made;
    if (clone.fork) {
      const snapshot = join(ROOT, "upstream", clone.to);
      if (!existsSync(snapshot)) {
        console.error(`${clone.to}: no upstream/${clone.to}: copy the clone there as it was before your changes`);
        failed = true;
        continue;
      }
      const merged = merge3(readTree(snapshot), before, made, gitMergeFile);
      for (const c of merged.conflicts) console.error(`${clone.to}: ${c}`);
      if (merged.conflicts.length) {
        console.error(`${clone.to}: resolve the conflicts in mods/${clone.to}, then make check`);
        failed = true;
      }
      writeTree(snapshot, made);
      after = merged.files;
    }
    writeTree(dest, after);
    const same = (a, b) => Boolean(a && b && a.equals(b));
    const changed = [...new Set([...before.keys(), ...after.keys()])].filter((n) => !same(before.get(n), after.get(n))).sort();
    console.log(`${clone.to}: from ${clone.from} ${version}${changed.length ? `, changed: ${changed.join(", ")}` : ", no change"}`);
  }
  writeFileSync(join(ROOT, "shared", "clone", "clones.js"), clonesModule(clones));
  for (const target of writeShared()) console.log(`wrote ${target}`);
  return failed ? 1 : 0;
}

function check() {
  const installed = installedHashes();
  let stale = false;
  for (const clone of loadClones()) {
    const manifest = join(ROOT, "mods", clone.to, "mod.json");
    if (!existsSync(manifest)) {
      console.error(`${clone.to}: no snapshot; run make sync-upstream`);
      stale = true;
      continue;
    }
    if (clone.fork && !existsSync(join(ROOT, "upstream", clone.to))) {
      console.error(`${clone.to}: no upstream/${clone.to}; the fork can't follow Herdr without it`);
      stale = true;
    }
    const recorded = JSON.parse(readFileSync(manifest, "utf8")).cloned_from?.files;
    const changed = drift(recorded, installed[clone.from]);
    if (changed.length) {
      console.error(`${clone.to}: Herdr's ${clone.from} changed (${changed.join(", ")}); run make sync-upstream`);
      stale = true;
    }
  }
  return stale ? 1 : 0;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const cmd = process.argv[2];
  if (cmd === "sync") process.exit(sync());
  else if (cmd === "check") process.exit(check());
  console.error("usage: node tools/vendor.mjs sync|check");
  process.exit(2);
}
