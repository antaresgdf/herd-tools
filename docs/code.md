# The code mod

**English** | [Русский](code.ru.md)

Viewing and editing code in Herdr, modeled on VS Code: the space's file tree, editor tabs, syntax colors,
search, code navigation through language servers (LSP), Markdown preview with Mermaid diagrams, image preview.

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
  - Preview: a file opened with one click replaces the previous preview. An edit, a second click, Enter or
    ⌘K Enter keeps it. An open file does not open twice: its tab is
    shown. Opening gives the file the keyboard.
  - The toolbar above the file: Go Back and Go Forward, word wrap (source text only), the Markdown preview's
    width (preview only), the Markdown preview toggle.
  - Banners, the status bar under the file: errors and warnings (a click opens Problems), the message under the
    cursor (the most severe one), Ln/Col, indentation, line ending, language, language server state. A narrow bar
    hides the line ending first, then indentation, language, Ln/Col. A Markdown preview shows no Ln/Col,
    indentation or line ending.
  - Closing a tab with Herdr's cross does not ask about unsaved text: the edits are kept as a backup and come back
    the next time the file opens (a notification says so). ⌘W in the editor asks.
  - Markdown opens as a preview (links to files open in the editor). ⇧⌘V, the button in the toolbar, the
    context menu or the palette command "Code: Toggle Markdown Preview" switch between the preview and the source.
    The preview is a centered page (up to 900 px) or the pane's full width: the toolbar button, the context menu
    or "Code: Toggle Markdown Full Width" switch every preview, and the choice is kept.
    A ` ```mermaid ` block shows as its diagram, in the theme's light or dark look. The renderer (merman) is a
    package installed on demand: until it is there, the block shows its code and an **Install merman** button.
    A diagram with an error shows the error above its code.
  - A diagram under the pointer shows two buttons: **Full Screen** (or a double click) and **Open in Browser**.
    Full screen fits the diagram to the window. The wheel and the trackpad move it, a drag moves it, ⌘ with the
    wheel or a pinch zooms around the pointer, up to 800%; ⌘= / ⌘- zoom, ⌘0 fits, ⌘1 shows 100%, a double click
    switches between fit and 100%. Esc closes. While it moves the diagram may look soft; a moment after it
    stops, the part on screen is drawn sharp. The browser gets an HTML page with the diagram's
    text as text: select and find it, zoom without limit.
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
- Diagrams: Herdr's Markdown view shows no images, so the preview draws the text between diagrams as separate
  views and each diagram as an image. `herdr-tools diagram` renders a block on this computer with
  [merman](https://github.com/Latias94/merman) (Mermaid without a browser) to SVG with the text as outlines.
  The SVGs (and the browser's pages) are cached in `~/.config/herdr-app/data/code/diagrams/` by source, look and renderer version (a new
  merman draws them anew); a diagram unused for 30 days leaves the cache. `herdr-tools diagram -out` writes each
  file whole (a temporary file and a rename), so copies of the mod never read half of one.

## Limits

- Language servers run on this computer only. In a space on another machine editing, the tree and search work
  (search and the Trash need the herdr-tools CLIs there: the mods install them), code navigation does not.
- Language servers install on demand: a file without a server shows **LSP: install …** in the status bar
  (a click, or the palette command "Code: Install Language Server", `code.installLsp`).
- No inline error marks, no completion and no hover popups at the cursor: `EditorState` gives no decorations and
  no cursor coordinates. Errors are in the status bar and Problems; the symbol description is above the status bar.
- Find in file selects a match but does not highlight all of them at once. No project-wide replace.
- Diagrams: only ` ```mermaid ` (or `~~~mermaid`) blocks at the start of a line; one in a blockquote stays code.
  A selection does not run across a diagram. merman's look can differ from Mermaid's in a browser. Its Linux
  build needs glibc 2.39 (Ubuntu 24.04, Debian 13) and a system font (Fontconfig).
- Full screen draws PNGs, not the SVG: Herdr draws an SVG at its drawn size and draws nothing for a very large
  one (a 2423×7671 diagram at 100% on a Retina screen), while it scales a PNG. `herdr-tools diagram -png`
  draws a backdrop of the whole diagram (4096 px on its longer side) that every gesture moves and scales, and,
  once a gesture stops, the part on screen at the zoom (`-region`, about 0.1 s), from merman's SVG with real
  text. The PNGs are drawn for a Retina screen.
- Project search results arrive all at once when ripgrep finishes.
