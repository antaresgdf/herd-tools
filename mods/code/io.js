// Files on this computer (on: null) or on another machine (on: its name),
// through `exec`. Reading and listing work the same everywhere; writing uses
// writeTextFile here (atomic, refuses a stale snapshot) and `hc file write`
// for another machine, after checking the file did not change.
import { exec, writeTextFile, appHome, notify, window } from "herdr";
import * as fs from "fs/promises";
import { hash } from "./lib/text.js";
import { sortEntries, parseStatus } from "./lib/tree.js";
import { filesArgs, rgArgs, parseRg } from "./lib/search.js";
import { fromBase64 } from "./lib/bytes.js";
import { join } from "./lib/paths.js";
import { rg, tool } from "./env.js";
import { openCommand } from "./lib/desktop.js";

// Limits: the editor edits up to EDIT_LIMIT and shows up to READ_LIMIT
// read-only, without highlighting; exec returns at most 8 MiB.
export const EDIT_LIMIT = 2 * 1024 * 1024;
export const READ_LIMIT = 7 * 1024 * 1024;
export const IMAGE_LIMIT = 5 * 1024 * 1024;
const PER_FOLDER = 3000;

export class ConflictError extends Error {
  constructor(path) {
    super(`${path} changed on disk`);
    this.name = "ConflictError";
  }
}


async function sh(script, args, on, timeout = 30000) {
  return exec("sh", ["-c", script, "herdr-code", ...args], { on, timeout });
}

function failed(r, what) {
  return new Error((r.stderr || r.stdout || `${what} failed`).trim());
}

// Pairs of NUL-ended fields: "D" path starts a folder ("X" path: not a
// folder), then "d" or "f" and a name per entry.
const LIST = 'max=$1; shift; for d in "$@"; do [ -d "$d" ] || { printf "X\\0%s\\0" "$d"; continue; }; printf "D\\0%s\\0" "$d"; n=0; '
  + 'for p in "$d"/* "$d"/.[!.]* "$d"/..?*; do [ -e "$p" ] || [ -L "$p" ] || continue; '
  + 'if [ -d "$p" ]; then k=d; else k=f; fi; printf "%s\\0%s\\0" "$k" "${p##*/}"; n=$((n+1)); [ "$n" -ge "$max" ] && break; done; done';

// listDirs lists folders in one exec: Map path → {entries (sorted:
// [{name, dir}]), limited (stopped at the per-folder limit)}, or null for a
// path that is not a folder.
export async function listDirs(paths, on) {
  const r = await sh(LIST, [String(PER_FOLDER), ...paths], on);
  if (r.code !== 0) throw failed(r, "Listing folders");
  const out = new Map(), fields = r.stdout.split("\0");
  let current = null;
  for (let i = 0; i + 1 < fields.length; i += 2) {
    const kind = fields[i], value = fields[i + 1];
    if (kind === "X") { out.set(value, null); current = null; }
    else if (kind === "D") { current = []; out.set(value, current); }
    else if (current) current.push({ name: value, dir: kind === "d" });
  }
  for (const [path, list] of out) if (list) out.set(path, { entries: sortEntries(list), limited: list.length >= PER_FOLDER });
  return out;
}

// The first line says what the file is; text follows it.
const READ = 'f=$1; [ -e "$f" ] || { echo missing; exit 0; }; [ -d "$f" ] && { echo dir; exit 0; }; '
  + 's=$(wc -c < "$f" | tr -d " "); m=$s; [ "$m" -gt 8000 ] && m=8000; '
  + 'n=$(head -c 8000 "$f" | LC_ALL=C tr -d "\\000" | wc -c | tr -d " "); '
  + '[ "$n" -ne "$m" ] && { echo "binary $s"; exit 0; }; [ "$s" -gt "$2" ] && { echo "large $s"; exit 0; }; '
  + 'echo "text $s"; cat "$f"';

// readFile reads a file for the editor: {kind: "text", size, raw} or
// {kind: "binary" | "large" | "missing" | "dir", size}.
export async function readFile(path, on) {
  const r = await sh(READ, [path, String(READ_LIMIT)], on, 60000);
  if (r.code !== 0) throw failed(r, "Reading the file");
  const nl = r.stdout.indexOf("\n");
  const [kind, size] = r.stdout.slice(0, nl < 0 ? undefined : nl).split(" ");
  if (kind !== "text") return { kind, size: Number(size) || 0 };
  return { kind, size: Number(size), raw: r.stdout.slice(nl + 1) };
}

// writeFile replaces a file's text if it still is `expected` (null: the file
// must not exist). Throws ConflictError otherwise.
export async function writeFile(path, raw, expected, on) {
  if (!on) {
    try {
      await writeTextFile(path, raw, expected);
    } catch (e) {
      // writeTextFile rejects a stale snapshot and any other failure alike:
      // the file's text tells them apart.
      const now = await readFile(path, on).catch(() => null);
      const current = now?.kind === "text" ? now.raw : now?.kind === "missing" ? null : undefined;
      if (current !== undefined && current !== expected) throw new ConflictError(path);
      throw e;
    }
    return;
  }
  const current = await readFile(path, on);
  const now = current.kind === "missing" ? null : current.kind === "text" ? current.raw : undefined;
  if (now === undefined || (now === null) !== (expected === null) || (now !== null && hash(now) !== hash(expected))) {
    throw new ConflictError(path);
  }
  const dir = `${appHome()}/data/code/tmp`;
  await fs.mkdir(dir, { recursive: true });
  const tmp = `${dir}/${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  await fs.writeFile(tmp, raw);
  try {
    const r = await exec("sh", ["-c", 'hc file write --on "$1" "$2" < "$3"', "herdr-code", on, path, tmp], { timeout: 60000 });
    if (r.code !== 0) throw failed(r, "Writing the file");
  } finally {
    await fs.unlink(tmp).catch(() => {});
  }
}

export async function createFile(path, on) {
  const r = await sh('[ -e "$1" ] && { echo "$1 already exists" >&2; exit 1; }; mkdir -p "$(dirname "$1")" && : > "$1"', [path], on);
  if (r.code !== 0) throw failed(r, "Creating the file");
}

export async function createFolder(path, on) {
  const r = await sh('[ -e "$1" ] && { echo "$1 already exists" >&2; exit 1; }; mkdir -p "$1"', [path], on);
  if (r.code !== 0) throw failed(r, "Creating the folder");
}

export async function rename(from, to, on) {
  const r = await sh('[ -e "$2" ] && { echo "$2 already exists" >&2; exit 1; }; mkdir -p "$(dirname "$2")" && mv -- "$1" "$2"', [from, to], on);
  if (r.code !== 0) throw failed(r, "Renaming");
}

// trash moves a path to the system's Trash with ws trash, so it can be brought back.
export async function trash(path, on) {
  const r = await tool("ws", ["trash", path], { on, timeout: 60000 });
  if (r.code !== 0) throw failed(r, "Moving to the Trash");
}

// readImage returns an image's bytes, read as base64 (exec gives text).
export async function readImage(path, on) {
  const r = await sh('s=$(wc -c < "$1" | tr -d " "); [ "$s" -gt "$2" ] && { echo "large $s"; exit 0; }; echo ok; base64 < "$1"', [path, String(IMAGE_LIMIT)], on, 60000);
  if (r.code !== 0) throw failed(r, "Reading the image");
  const nl = r.stdout.indexOf("\n");
  const head = r.stdout.slice(0, nl);
  if (head !== "ok") return { large: Number(head.split(" ")[1]) };
  return { bytes: fromBase64(r.stdout.slice(nl + 1)) };
}

// cacheImage puts an image where `image()` can show it: images only load
// from the app's folder. Named by content, so a changed file shows anew.
export async function cacheImage(bytes, ext) {
  let h = 0x811c9dc5;
  for (let i = 0; i < bytes.length; i += Math.max(1, bytes.length >> 16)) h = Math.imul(h ^ bytes[i], 0x01000193);
  const name = `${(h >>> 0).toString(36)}-${bytes.length.toString(36)}.${ext}`;
  const dir = `${appHome()}/data/code/images`;
  await fs.mkdir(dir, { recursive: true });
  const full = `${dir}/${name}`;
  if (!(await fs.exists(full))) await fs.writeFile(full, bytes);
  return `data/code/images/${name}`;
}

// listFiles lists a workspace's files for Quick Open, relative to root.
export async function listFiles(root, on) {
  const r = await rg(filesArgs, { cwd: root, on, timeout: 60000 });
  if (r.code !== 0 && r.code !== 1) throw failed(r, "Listing files");
  return r.stdout.split("\n").filter(Boolean).map((p) => p.replace(/^\.\//, ""));
}

export async function searchText(root, options, on) {
  const r = await rg(rgArgs(options), { cwd: root, on, timeout: 120000 });
  if (r.code === 1) return { files: [], total: 0, truncated: false };
  if (r.code !== 0 && !r.stdout) throw failed(r, "Searching");
  return parseRg(r.stdout);
}

// repositories finds the Git repositories of a workspace: the root itself,
// else, in a ws project or task (.ws.json, .ws-task.json), its immediate
// subfolders that are repositories. Other folders (a home folder) have none:
// scanning every clone under them would keep Git busy.
export async function repositories(root, on) {
  const r = await sh('[ -e "$1/.git" ] && { echo; exit 0; }; [ -e "$1/.ws.json" ] || [ -e "$1/.ws-task.json" ] || exit 0; '
    + 'for d in "$1"/*/; do [ -e "$d.git" ] && { d=${d%/}; echo "${d##*/}"; }; done; exit 0', [root], on);
  if (r.code !== 0) return [];
  if (r.stdout === "\n") return [""];
  return r.stdout.split("\n").filter(Boolean);
}

// gitStatus reads the status of each repository: [{repo, status}].
export async function gitStatus(root, repos, on) {
  const out = [];
  for (const repo of repos) {
    const r = await exec("git", ["--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching"],
      { cwd: join(root, repo), on, timeout: 30000 }).catch(() => null);
    if (r?.code === 0) out.push({ repo, status: parseStatus(r.stdout) });
  }
  return out;
}

// editorconfigs reads the .editorconfig files from path's folder up to "/":
// [{dir, text}], nearest first.
export async function editorconfigs(path, on) {
  const r = await sh('d=$(dirname "$1"); while :; do [ -f "$d/.editorconfig" ] && { printf "%s\\0" "$d"; cat "$d/.editorconfig"; printf "\\0"; }; [ "$d" = / ] && break; d=$(dirname "$d"); done; exit 0', [path], on);
  const fields = r.stdout.split("\0"), out = [];
  for (let i = 0; i + 1 < fields.length; i += 2) out.push({ dir: fields[i], text: fields[i + 1] });
  return out;
}

// workspaceRoot is the folder a workspace shows for dir: the ws project or
// task it is in, else its Git repository, else dir itself.
export async function workspaceRoot(dir, on) {
  const ws = await tool("ws", ["-C", dir, "where", "--json"], { on, timeout: 10000 }).catch(() => null);
  if (ws?.code === 0) {
    const where = JSON.parse(ws.stdout || "null");
    if (where?.dir) return { root: where.dir, name: where.task || where.project };
  }
  const git = await exec("git", ["rev-parse", "--show-toplevel"], { cwd: dir, on, timeout: 10000 }).catch(() => null);
  const root = git?.code === 0 ? git.stdout.trim() : dir;
  return { root, name: root.slice(root.lastIndexOf("/") + 1) || root };
}

// readLines reads some lines of many files in one exec: requests are
// [{path, lines: [0-based]}]; returns Map path → sparse array of lines.
export async function readLines(requests, on) {
  const out = new Map();
  if (!requests.length) return out;
  const args = requests.flatMap((r) => [r.path, ` ${r.lines.map((l) => l + 1).join(" ")} `]);
  const mark = "\u0001file ";
  const script = 'while [ $# -gt 1 ]; do printf "\\001file %s\\n" "$1"; '
    + 'awk -v want="$2" \'index(want, " " NR " ") { print NR "\\t" $0 }\' "$1" 2>/dev/null; shift 2; done; exit 0';
  const r = await sh(script, args, on, 60000);
  let current = null;
  for (const line of r.stdout.split("\n")) {
    if (line.startsWith(mark)) { current = []; out.set(line.slice(mark.length), current); continue; }
    const tab = line.indexOf("\t");
    if (current && tab > 0) current[Number(line.slice(0, tab)) - 1] = line.slice(tab + 1);
  }
  return out;
}

// probe says what a path is without reading it: "missing", "dir",
// "binary" or "text".
export async function probe(path, on) {
  const r = await sh('[ -e "$1" ] || { echo missing; exit 0; }; [ -d "$1" ] && { echo dir; exit 0; }; '
    + 'm=$(head -c 8000 "$1" | wc -c | tr -d " "); n=$(head -c 8000 "$1" | LC_ALL=C tr -d "\\000" | wc -c | tr -d " "); '
    + '[ "$n" -ne "$m" ] && echo binary || echo text', [path], on);
  return r.stdout.trim();
}

export async function exists(path, on) {
  const r = await sh('[ -e "$1" ]', [path], on);
  return r.code === 0;
}

// openOnDesktop opens a URL or path with this computer's desktop, or shows a
// file in its folder (reveal); a failure is shown, not swallowed.
export async function openOnDesktop(target, reveal = false) {
  const platform = window()?.platform;
  const cmd = platform ? openCommand(platform, target, reveal) : null;
  if (!cmd) {
    notify({ title: "Cannot open", body: `Opening ${target} is not supported here.`, level: "warning" });
    return;
  }
  try {
    const r = await exec(cmd[0], cmd[1], { timeout: 15000 });
    if (r.code !== 0) throw new Error(r.stderr.trim() || `${cmd[0]} exited with code ${r.code}`);
  } catch (e) {
    notify({ title: `Cannot open ${target}`, body: String(e?.message ?? e), level: "error" });
  }
}
