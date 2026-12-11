# The code mod

**English** | [Русский](code.ru.md)

Viewing and editing code in Herdr, modeled on VS Code: the space's file tree, editor tabs, syntax colors,
search, code navigation through language servers (LSP), Markdown and image preview.

- `mods/code/` — the `code` mod (installed into `~/.config/herdr-app/mods/code`).
- `lspd/` — the language-server daemon (see [lspd/README.md](../lspd/README.md),
  protocol — [lspd/PROTOCOL.md](../lspd/PROTOCOL.md)). `herdr-tools lsp ensure` starts it.
- `keys.json` at the repository root — the editor's keys; on install the agent merges them into Herdr's `keys.json`.

## Install

Installed with the whole environment: see [README](../README.md#install). The `herdr-ws` layout holds the `code`
panel and the **Files** button in the tab row.

## What you see

- **Files button** in the tab row (next to Repos), ⇧⌘E — the side panel:
  - *Files* — the tree of the shown space's working folder: a ws task or project, otherwise a git repository,
    otherwise the folder. Folders first, names in natural order (`file2` before `file10`), a chain of single
    folders on one row (`src/main/java`). Color is the git status (a dot for a folder); files from `.gitignore`
    are dimmed (the eye in the header hides them). A dot marks an unsaved file, a red number LSP errors. The
    editor's active file is expanded and selected. Click — a preview tab, double click or Enter — a regular
    tab. Arrows, Enter, Space, F2, ⌘⌫. Right click: open, open to the side, new file or folder (the name
    `a/b.go` creates folders), find in folder, open a terminal, reveal in Finder (on Linux — open the folder),
    copy path, rename, move to Trash (with confirmation).
  - *Search* — project search through ripgrep: `.gitignore` is respected, dotfiles are searched, `.git` is not.
    Match case (Aa), whole word (ab), regex (.*), include/exclude filters. Searches as you type.
  - *Problems* — errors and warnings of the language servers for open files.
  - *References* — results of "Find all references" and of several definitions.
- **A file is a Herdr tab**, like an editor tab in VS Code: beside the space's terminals and agents, and Herdr
  switches them with its own keys (⇧⌘[ / ⇧⌘]). The pane title is the file's path in the project, the tab name is
  the file name (`● ` before it — unsaved edits). You can split a terminal next to it.
  - Preview: a file opened with one click replaces the previous preview ("Preview" in the status bar). An edit,
    a second click, Enter, a click on "Preview" or ⌘K Enter keeps it. An open file does not open twice: its tab is
    shown. Opening gives the file the keyboard.
  - Banners, status bar: errors and warnings, the message under the cursor, Ln/Col, indentation, line ending,
    language, language server state.
  - Closing a tab with Herdr's cross does not ask about unsaved text: the edits are kept as a backup and come back
    the next time the file opens (a notification says so). ⌘W in the editor asks.
  - Markdown opens as a preview (links to files open in the editor), ⇧⌘V — the source.
    Images (PNG, JPEG, GIF, WebP, BMP, ICO, SVG): size, fit or 100% on click.
    Binary and too large files do not open.
  - An agent or a script opens a file the same way:
    `herdr-app do tab.new '{"name":"main.go","mod":"code","props":{"view":"editor","id":"x1","path":"/abs/main.go","line":12}}'`.
- **Quick Open** (⌘P in the editor, palette "Code: Go to File…"): fuzzy file search (`main.go:12` — to a line),
  `:` — line, `@` — symbol in the file, `#` — symbol in the project. An empty query lists recent files.
- **Links in the terminal**: ⌘-click on `path:line:col` opens the file in its space. Folders and binary files
  other than images (PDF, archives) open in the system, as before.

## Keys (in the editor)

| Key | Action |
|---|---|
| ⌘S / ⌥⌘S | save / save all |
| ⌘W | close the file (asks about unsaved text) |
| ⌘K Enter | keep the preview open |
| ⌘P, ⌃G, ⇧⌘O, ⌘T | Quick Open: file, line, symbol in file, symbol in project |
| ⌘F / ⌥⌘F, ⌘G / ⇧⌘G | find / replace, next / previous |
| ⇧⌘F | project search (with the selected text) |
| F12, ⌘F12, ⇧F12 | definition, implementations, all references; ⌘-click — definition |
| F2 | rename symbol |
| ⌘K ⌘I | description of the symbol under the cursor |
| ⌃- / ⌃⇧- | back / forward through jumps |
| ⇧⌘V, ⌥Z | Markdown preview, word wrap |
| ⇧⌘E, ⇧⌘M | Files panel, Problems (outside the editor too) |

On install the agent adds them to `keys.json` (the `mod:code` section and three global keys). It does not
replace a key you already bound to something else without asking you.

## How it works

- Files are read and written through `exec` (the same on this computer and on other machines), except writes
  here: `writeTextFile` writes atomically and only if the file has not changed since it was read. On another
  machine the write goes through `hc file write`, after a check that the file has not changed.
- Conflict: the file changed outside the editor (for example, by an agent). A clean buffer just reloads. With
  unsaved edits — a banner and a diff: keep yours, take the disk's.
- Hot exit: one second after an edit, unsaved text is copied to `~/.config/herdr-app/data/code/backups/` and comes
  back the next time the file opens. If the file changed since then — a banner: compare, restore, discard.
- Line endings (LF/CRLF), BOM and encoding are kept. A non-UTF-8 file opens read-only.
  `.editorconfig`: indentation, `trim_trailing_whitespace`, `insert_final_newline`; without it the indentation is
  guessed from the file.
- Up to 2 MB — editing with syntax colors; up to 7 MB — read-only without colors; larger — does not open.
- Herdr's `EditorState` gives the syntax colors. It has no TypeScript grammar: TS uses the JavaScript grammar.
- Herdr shows images only from its own folder: the mod copies them to `~/.config/herdr-app/data/code/images/`.

## Limits

- Language servers run on this computer only. In a space on another machine editing, the tree and search work
  (search and the Trash need the herdr-tools CLIs there: the mods install them), code navigation does not.
- Language servers install on demand: a file without a server shows **LSP: install …** in the status bar
  (a click, or the palette command "Code: Install Language Server", `code.installLsp`).
- No inline error marks, no completion and no hover popups at the cursor: `EditorState` gives no decorations and
  no cursor coordinates. Errors are in the status bar and Problems; the symbol description is above the status bar.
- Find in file selects a match but does not highlight all of them at once. No project-wide replace.
- Project search results arrive all at once when ripgrep finishes.
