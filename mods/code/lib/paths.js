// POSIX paths of the files the editor opens (on this computer or another
// machine; both are Unix here).

export function join(dir, rel) {
  if (!rel) return dir;
  return `${dir.endsWith("/") ? dir.slice(0, -1) : dir}/${rel}`;
}

export function dirname(path) {
  const i = path.lastIndexOf("/");
  return i <= 0 ? "/" : path.slice(0, i);
}

// relative is path inside root without the root, or null when outside.
export function relative(root, path) {
  if (path === root) return "";
  const prefix = root.endsWith("/") ? root : root + "/";
  return path.startsWith(prefix) ? path.slice(prefix.length) : null;
}

// ancestors lists path's folders from its own up to stop (inclusive), or to "/".
export function ancestors(path, stop = "/") {
  const out = [];
  for (let d = dirname(path); ; d = dirname(d)) {
    out.push(d);
    if (d === stop || d === "/") break;
  }
  return out;
}

// normalize resolves "." and ".." in an absolute path.
export function normalize(path) {
  const parts = [];
  for (const p of path.split("/")) {
    if (!p || p === ".") continue;
    if (p === "..") parts.pop(); else parts.push(p);
  }
  return "/" + parts.join("/");
}

// resolve makes a link's path absolute against a folder.
export function resolve(base, path) {
  return normalize(path.startsWith("/") ? path : `${base}/${path}`);
}

// validName checks a name typed for a new or renamed file: no slashes
// beyond folders to create, no empty parts, no "." or "..".
export function validName(name) {
  if (!name || name.startsWith("/") || name.endsWith("/")) return false;
  return name.split("/").every((p) => p && p !== "." && p !== ".." && !p.includes("\0"));
}
