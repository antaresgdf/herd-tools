// Cmd-clicked file paths in terminals open in the editor of the terminal's
// space, at the line and column the path names (`main.go:12:5`). Folders,
// missing paths and binary files other than images (a PDF, an archive) pass
// to the next handler, so the system opens them as before.
import { spaces } from "herdr";
import { workspaceOf, openFile } from "./context.js";
import { probe } from "./io.js";
import { resolve } from "./lib/paths.js";
import { languageOf } from "./lib/lang.js";

export async function handleLink({ link, source }) {
  if (link.kind !== "file" || !source.space) return "pass";
  const space = spaces().find((s) => s.id === source.space);
  if (!space) return "pass";
  const machine = space.machine ?? null;
  let path = link.path;
  if (!path) {
    // Remote and unresolved paths: the raw text, resolved against the terminal's folder.
    const raw = link.raw.replace(/^file:\/\//, "").replace(/(:\d+){1,2}$|#L\d+.*$/, "");
    if (!raw || !source.cwd) return "pass";
    path = resolve(source.cwd, raw);
  }
  const kind = await probe(path, machine);
  if (kind === "missing" || kind === "dir") return "pass";
  if (kind === "binary" && languageOf(path).viewer !== "image") return "pass";
  const ws = await workspaceOf(space).catch(() => null);
  openFile({ space: space.id, root: ws?.root ?? path.slice(0, path.lastIndexOf("/")), machine, path, line: link.line ?? null, column: link.column ?? null });
  return "handled";
}
