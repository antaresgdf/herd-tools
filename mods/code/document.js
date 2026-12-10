// One open file of an editor group: what it is, its editor state, and its
// relation to the file on disk (saved, changed on disk, in conflict) and to
// its backup (unsaved text kept across restarts, as VS Code's hot exit).
import { EditorState } from "gpui-base";
import { settings, theme, appHome } from "herdr";
import * as fs from "fs/promises";
import * as io from "./io.js";
import { fromDisk, toDisk, utf8Length, detectIndent, hash } from "./lib/text.js";
import { resolve as resolveEditorconfig } from "./lib/editorconfig.js";
import { languageOf, extension } from "./lib/lang.js";
import { imageSize } from "./lib/bytes.js";

const BACKUPS = () => `${appHome()}/data/code/backups`;

export function syntaxColors(t) {
  return {
    keyword: t.ansi5, string: t.ansi2, comment: t.dim, function: t.ansi4, type: t.ansi3, number: t.ansi1,
    constant: t.ansi6, boolean: t.ansi6, "string.escape": t.ansi6, operator: t.muted, punctuation: t.muted,
    heading: t.ansi4, strong: t.foreground, code: t.ansi2, quote: t.dim, list: t.ansi5, link: t.ansi4,
  };
}

function backupKey(machine, path) {
  return hash(`${machine ?? ""}\0${path}`).toString(36);
}

export class Doc {
  constructor(path, machine) {
    this.path = path;
    this.machine = machine;
    this.lang = languageOf(path);
    this.kind = "loading"; // loading | text | image | binary | large | missing | dir | error
    this.state = null;
    this.readonly = false;
    this.notice = null; // why a text file is read-only
    this.size = 0;
    this.format = { bom: false, eol: "\n" };
    this.diskRaw = null; // the file's text as last read or written
    this.savedText = ""; // the editor's text that matches diskRaw
    this.dirty = false;
    this.conflict = null; // {kind: "save" | "disk" | "backup", raw?: string, text?: string}
    this.settings = { tabs: false, size: 2, trimTrailingWhitespace: false, insertFinalNewline: null };
    this.mode = this.lang.viewer === "markdown" ? "preview" : "source";
    this.image = null;
    this.error = null;
    this.lsp = null; // {server, root} once a language server has the file
    this.diagnostics = [];
    this.saving = false;
  }

  get name() {
    return this.path.slice(this.path.lastIndexOf("/") + 1);
  }

  get editable() {
    return this.kind === "text" && !this.readonly;
  }

  // load reads the file; onChange(doc, cx) is called on every edit.
  async load(onChange) {
    try {
      if (this.lang.viewer === "image") return await this.loadImage();
      const file = await io.readFile(this.path, this.machine);
      this.size = file.size;
      if (file.kind !== "text") { this.kind = file.kind; return; }
      const { text, format } = fromDisk(file.raw);
      this.format = format;
      this.diskRaw = file.raw;
      this.savedText = text;
      if (utf8Length(file.raw) !== file.size) {
        this.readonly = true;
        this.notice = "This file is not UTF-8: it is shown read-only, as the editor would change its bytes on save.";
      } else if (file.size > io.EDIT_LIMIT) {
        this.readonly = true;
        this.notice = `Large file (${(file.size / 1048576).toFixed(1)} MB): read-only, without highlighting.`;
      }
      const ec = resolveEditorconfig(this.path, await io.editorconfigs(this.path, this.machine).catch(() => []));
      const guess = detectIndent(text);
      this.settings = {
        tabs: ec.tabs ?? guess.tabs, size: ec.size ?? guess.size,
        trimTrailingWhitespace: ec.trimTrailingWhitespace, insertFinalNewline: ec.insertFinalNewline,
      };
      const backup = this.readonly ? null : await this.readBackup();
      let value = text;
      if (backup && backup.base === hash(file.raw)) {
        value = backup.text;
        this.conflict = { kind: "restored" };
      } else if (backup) {
        this.conflict = { kind: "backup", text: backup.text };
      }
      const s = /** @type {any} */ (settings());
      this.state = EditorState.new({
        language: file.size > io.EDIT_LIMIT ? "text" : this.lang.grammar,
        value, readonly: this.readonly, font_family: s.font_family, font_size: s.font_size,
        tab_size: this.settings.size, hard_tabs: this.settings.tabs, syntax: syntaxColors(theme()),
      });
      this.dirty = value !== this.savedText;
      this.state.on("change", (_e, cx) => onChange(this, cx));
      this.kind = "text";
    } catch (e) {
      this.kind = "error";
      this.error = String(e?.message ?? e);
    }
  }

  async loadImage() {
    const r = await io.readImage(this.path, this.machine);
    if (r.large) { this.kind = "large"; this.size = r.large; return; }
    const ext = extension(this.path);
    this.image = { src: await io.cacheImage(r.bytes, ext), size: r.bytes.length, dims: ext === "svg" ? null : imageSize(r.bytes) };
    this.size = r.bytes.length;
    this.kind = "image";
  }

  text() {
    return this.state ? this.state.value() : "";
  }

  // updateDirty compares the editor's text with the saved one: undoing back
  // to it makes the file clean again.
  updateDirty() {
    const was = this.dirty;
    this.dirty = this.state ? this.state.value() !== this.savedText : false;
    return was !== this.dirty;
  }

  // save writes the editor's text in the file's format. A file changed on
  // disk since it was read is not overwritten: conflict is set instead.
  async save({ overwrite = false } = {}) {
    if (!this.editable || this.saving) return false;
    this.saving = true;
    try {
      const text = this.state.value();
      const raw = toDisk(text, this.format, this.settings);
      let expected = this.diskRaw;
      if (overwrite) {
        const now = await io.readFile(this.path, this.machine);
        expected = now.kind === "text" ? now.raw : now.kind === "missing" ? null : this.diskRaw;
      }
      await io.writeFile(this.path, raw, expected, this.machine);
      // Rules applied on save (trailing whitespace, final newline) change the text too.
      const shown = fromDisk(raw).text;
      if (shown !== text) this.setText(shown);
      this.diskRaw = raw;
      this.savedText = shown;
      this.dirty = false;
      this.conflict = null;
      await this.dropBackup();
      return true;
    } catch (e) {
      if (e instanceof io.ConflictError) {
        const now = await io.readFile(this.path, this.machine).catch(() => null);
        this.conflict = { kind: "save", raw: now?.kind === "text" ? now.raw : "" };
        return false;
      }
      throw e;
    } finally {
      this.saving = false;
    }
  }

  // setText replaces the editor's text, keeping the cursor where it was.
  setText(text) {
    const sel = this.state.selected_range();
    this.state.set_value(text);
    const at = Math.min(sel.start, text.length);
    this.state.set_selected_range({ start: at, end: at });
  }

  // reload takes the file from disk. A clean buffer follows the disk; a
  // dirty one keeps its text and reports the change as a conflict.
  // Returns true when the editor's text changed.
  async reload({ discard = false } = {}) {
    if (this.kind !== "text") return false;
    const file = await io.readFile(this.path, this.machine);
    if (file.kind === "missing") { this.conflict = { kind: "deleted" }; return false; }
    if (file.kind !== "text" || file.raw === this.diskRaw) {
      if (this.conflict?.kind === "deleted" && file.kind === "text") this.conflict = null;
      return false;
    }
    if (this.dirty && !discard) {
      this.conflict = { kind: "disk", raw: file.raw };
      return false;
    }
    const { text, format } = fromDisk(file.raw);
    this.format = format;
    this.diskRaw = file.raw;
    this.savedText = text;
    this.size = file.size;
    this.conflict = null;
    this.setText(text);
    this.dirty = false;
    await this.dropBackup();
    return true;
  }

  // keepMine resolves a disk conflict for the editor: the disk's version
  // becomes the base, so the next save overwrites it.
  keepMine() {
    if (this.conflict?.raw !== undefined) this.diskRaw = this.conflict.raw;
    this.savedText = fromDisk(this.diskRaw ?? "").text;
    this.conflict = null;
    this.updateDirty();
  }

  restoreBackup() {
    if (this.conflict?.kind !== "backup") return;
    this.setText(this.conflict.text);
    this.conflict = null;
    this.updateDirty();
  }

  async discardBackup() {
    this.conflict = null;
    await this.dropBackup();
  }

  async readBackup() {
    try {
      const data = JSON.parse(await fs.readFile(`${BACKUPS()}/${backupKey(this.machine, this.path)}.json`, "utf8"));
      return data?.path === this.path && typeof data.text === "string" ? data : null;
    } catch {
      return null;
    }
  }

  // backup keeps unsaved text for the next start; a clean file has none.
  async backup() {
    if (!this.dirty) return this.dropBackup();
    await fs.mkdir(BACKUPS(), { recursive: true });
    await fs.writeFile(`${BACKUPS()}/${backupKey(this.machine, this.path)}.json`,
      JSON.stringify({ path: this.path, machine: this.machine, base: hash(this.diskRaw ?? ""), text: this.state.value(), at: Date.now() }));
  }

  async dropBackup() {
    await fs.unlink(`${BACKUPS()}/${backupKey(this.machine, this.path)}.json`).catch(() => {});
  }

  release() {
    this.state?.release();
    this.state = null;
  }
}
