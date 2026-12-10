// The Explorer's tree as data: sorted folder listings, the rows on screen
// (with single-folder chains compacted, as VS Code's explorer.compactFolders),
// and Git decorations that also mark every parent folder.

// HIDDEN are names never shown, as VS Code's files.exclude defaults.
export const HIDDEN = new Set([".git", ".DS_Store", ".svn", ".hg", "Thumbs.db"]);

// naturalCompare orders names case-insensitively with numbers by value
// ("file2" before "file10"). The mod runtime has no Intl.Collator.
export function naturalCompare(a, b) {
  const x = a.toLowerCase(), y = b.toLowerCase();
  let i = 0, j = 0;
  while (i < x.length && j < y.length) {
    const cx = x[i], cy = y[j];
    if (cx >= "0" && cx <= "9" && cy >= "0" && cy <= "9") {
      let ei = i, ej = j;
      while (ei < x.length && x[ei] >= "0" && x[ei] <= "9") ei++;
      while (ej < y.length && y[ej] >= "0" && y[ej] <= "9") ej++;
      const nx = x.slice(i, ei).replace(/^0+/, ""), ny = y.slice(j, ej).replace(/^0+/, "");
      if (nx.length !== ny.length) return nx.length - ny.length;
      if (nx !== ny) return nx < ny ? -1 : 1;
      i = ei; j = ej;
      continue;
    }
    if (cx !== cy) return cx < cy ? -1 : 1;
    i++; j++;
  }
  return (x.length - i) - (y.length - j) || (a < b ? -1 : a > b ? 1 : 0);
}

export function sortEntries(entries) {
  return [...entries].sort((a, b) => Number(b.dir) - Number(a.dir) || naturalCompare(a.name, b.name));
}

// rows lists what the tree shows: depth-first, children of expanded folders
// only. listings maps a folder's relative path ("" for the root) to its
// sorted entries. A folder whose only entry is a folder shows as one row
// "a/b" when compact; the row's path is the deepest folder, head the first.
/**
 * @param {Map<string, { name: string, dir: boolean }[]>} listings
 * @param {Set<string>} expanded
 * @param {{ compact?: boolean, showIgnored?: boolean, ignored?: (path: string) => boolean }} [options]
 */
export function rows(listings, expanded, { compact = true, showIgnored = true, ignored = () => false } = {}) {
  const out = [];
  const walk = (prefix, depth) => {
    for (const entry of listings.get(prefix) ?? []) {
      if (HIDDEN.has(entry.name)) continue;
      let path = prefix ? `${prefix}/${entry.name}` : entry.name;
      if (!showIgnored && ignored(path)) continue;
      const head = path;
      let name = entry.name;
      if (entry.dir && compact) {
        for (;;) {
          const children = (listings.get(path) ?? []).filter((e) => !HIDDEN.has(e.name));
          if (!expanded.has(path) || children.length !== 1 || !children[0].dir) break;
          path = `${path}/${children[0].name}`;
          name = `${name}/${children[0].name}`;
        }
      }
      const open = entry.dir && expanded.has(path);
      out.push({ path, head, name, dir: entry.dir, depth, open, loaded: listings.has(path) });
      if (open) walk(path, depth + 1);
    }
  };
  walk("", 0);
  return out;
}

// parseStatus reads `git status --porcelain=v1 -z` of a repository. Paths are
// relative to the repository. Returns {changes: Map path→code, ignored: [paths]}
// where an ignored directory ends with "/".
export function parseStatus(stdout) {
  const changes = new Map(), ignored = [];
  const fields = stdout.split("\0");
  for (let i = 0; i < fields.length; i++) {
    const entry = fields[i];
    if (entry.length < 4) continue;
    const xy = entry.slice(0, 2), path = entry.slice(3);
    if (xy === "!!") { ignored.push(path); continue; }
    if (xy[0] === "R" || xy[0] === "C") i++; // the original path follows
    changes.set(path.replace(/\/$/, ""), statusCode(xy));
  }
  return { changes, ignored };
}

// statusCode maps a porcelain XY to one letter: A added or untracked,
// D deleted, U conflict, R renamed, M modified.
export function statusCode(xy) {
  if (xy === "??") return "A";
  if (xy.includes("U") || xy === "AA" || xy === "DD") return "U";
  if (xy.includes("A")) return "A";
  if (xy.includes("D")) return "D";
  if (xy.includes("R")) return "R";
  return "M";
}

const WEIGHT = { U: 4, D: 3, M: 2, R: 2, A: 1 };

// Decorations answers the Git state of a file or folder of the tree. Paths
// are relative to the tree's root; repos lists each repository's path
// relative to the root ("" when the root is the repository).
export class Decorations {
  constructor() {
    this.files = new Map();
    this.folders = new Map();
    this.ignoredFiles = new Set();
    this.ignoredDirs = [];
  }

  addRepo(repo, { changes, ignored }) {
    const join = (p) => (repo ? `${repo}/${p}` : p);
    for (const [path, code] of changes) {
      const full = join(path);
      this.files.set(full, code);
      for (let i = full.lastIndexOf("/"); i > 0; i = full.lastIndexOf("/", i - 1)) {
        const dir = full.slice(0, i);
        const was = this.folders.get(dir);
        if (!was || WEIGHT[code] > WEIGHT[was]) this.folders.set(dir, code);
      }
      if (repo) {
        const was = this.folders.get(repo);
        if (!was || WEIGHT[code] > WEIGHT[was]) this.folders.set(repo, code);
      }
    }
    for (const path of ignored) {
      if (path.endsWith("/")) this.ignoredDirs.push(join(path.slice(0, -1)));
      else this.ignoredFiles.add(join(path));
    }
  }

  status(path, dir) {
    return (dir ? this.folders.get(path) : this.files.get(path)) ?? null;
  }

  ignored(path) {
    if (this.ignoredFiles.has(path)) return true;
    return this.ignoredDirs.some((d) => path === d || path.startsWith(d + "/"));
  }
}
