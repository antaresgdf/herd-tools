# Changelog

All notable changes to herdr-tools. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/). `make release` and `make publish` refuse a
version without a section here, and the GitHub release takes its notes from that section.

## [Unreleased]

## [0.9.1] - 2026-12-12

### Fixed

- The Limits block hid windows such as Claude Code's `7d Fable` and Extra when usage was low. The wide sidebar
  now shows every reported window on its own row.

## [0.9.0] - 2026-12-12

Spaces on other machines (`hc machine ls`): the panels, the editor and the dialogs work there, with that machine's
files, git, language servers and agents. The CLIs offer API 8.

### Added

- Repos panel in a space on another machine: its screens, the diff tab and the dialogs run `ws` there, and the
  header names the machine. A failure names it too; a git sign-in failure there (fetch, pull, push, clone,
  `ws up`) says to give that machine its own key or run `gh auth setup-git` there.
- A dialog for the passphrase of an SSH key that is locked on another machine. Its agent (gnome-keyring) asks on
  that machine's own screen, and fetch, pull or push waited five minutes without a word. Now git there gives up
  after 10 seconds, the dialog takes the passphrase here and gives it to `ssh-add` on the machine
  (`herdr-tools unlock`), and the Repos panel repeats the run. The passphrase is stored nowhere.
- Language servers in a space on another machine (ssh): definition, references, rename, symbols and Problems.
  `herdr-tools lsp remote -on MACHINE` starts that machine's daemon in a terminal of hc there and forwards a port to
  it on hc's own ssh connection. `herdr-tools lsp install -on MACHINE` installs their packages there; from a release
  installed from a dist folder this computer sends them. A machine reached with `--via` has none.
- New space: a row of machines picks where the space goes, and Browse… on another machine lists its folders.
- Plan limits and tokens of other machines: the Limits block and the Activity tab ask every machine Herdr reaches
  with its own `herdr-agents` and sign-ins. An account shows once (`herdr-agents limits` names it by a hash of
  its id: Claude Code's `accountUuid`, Codex's account id); another account shows as "Claude Code · vps".
- Agents settings: a row of machines on the Agents and Skills tabs; installed agents and Herdr's skills are each
  machine's own. New task says when the default agent is not installed on the space's machine, instead of starting
  a terminal without a word.
- `herdr-tools doctor -on MACHINE` and `herdr-tools uninstall -on MACHINE [-version V]`: check or remove the
  install on a machine; `uninstall -version V` removes one release not in use.
- `herdr-tools install -keep-newer`: a newer release in use stays, this one goes beside it.
- `herdr-tools fs read|stat|ls|write`: the editor's file access and New space's folder list on another machine.
- `doctor` on Linux names the package manager for a missing git and says when the C library is musl (the CLIs
  work there; the language servers and the diagram renderer do not).
- `make measure-remote M=MACHINE`: what a machine costs the mods (round trip, reads, herdr-core's exec limit).

### Changed

- On another machine the mods run the release in use here by its version (`versions/V/bin`), so computers with
  different releases can use one machine. `install -on` puts a release beside the others, sends nothing to a
  machine that has that build of it, and lets one copy of the mods here send at a time. A release no mod has asked
  for in 30 days goes at the next install there.
- The editor on another machine saves through `herdr-tools fs write`: it checks that the file is the one last read
  and replaces it whole, one save at a time, keeping its mode; a new file gets the mode the umask leaves. A poll is
  one stat, and a file is read again only when it changed; a file in a tab behind others is polled every 30 seconds
  instead of 4.
- The language-server daemon's files are named after the release: `lspd-<version>.json` and `lspd-<version>.log`
  (were `lspd.json`, `lspd.log`), so each release keeps its own daemon and installs its packages from its own source.
- A machine Herdr reports unavailable is not asked; a copy of a mod runs at most 3 programs at once on a machine
  (herdr-core runs 16 there for everyone). The errors say when the connection went during a command.
- A failed install is tried again after 1, 5, 15 and then 60 minutes instead of at every call, with one
  notification and the command to run by hand.
- `doctor` checks the release it runs from and `current` apart.
- The commands of `herdr-tools` refuse an empty flag value (an unset variable in a script).

### Fixed

- Repos panel in a space on another machine: status, fetch, pull, push, stage, discard, commit, ✦ Generate,
  history, branches, tags and the diff tab ran `ws` on this computer against the machine's path. Where the same
  path existed here, they changed the local repository. A diff tab opened before this release asks to open the
  diff again.
- `uninstall` ignored arguments that are not flags and removed the whole install; it and `doctor` refuse them now.
- A move to another space left the last one's Repos report and Files tree in place until the new one's came, and
  their buttons acted on the place left. They go at once now, and a file operation started there does not open or
  delete anything at the next place.
- Repos: the commit message, the tag and the origin you type stay with their repository, project and machine.
- The editor: unsaved text kept from an earlier session was deleted when its file changed again before you
  answered, and could not be reached once the file was gone or binary.
- The editor: a rename (or another edit by the language server) of a file that is not open was applied to the
  unsaved text kept for it, at the positions of the text on disk. It now changes the file and keeps that text on
  offer, and it reaches files open in other spaces.
- The editor: Overwrite with Mine wrote over a file that had become binary or too large, and over a change made after
  the diff was shown. A file that became non-UTF-8 while open was taken into the editor, and a save changed its
  bytes. A failed overwrite from the conflict's bar said nothing.
- The editor: text typed while a save or Use Disk Version ran could be lost, and a tab closed with Save closed over
  it.
- The editor on another machine: a poll that read the file while a save landed could put the old text back;
  Quick Open's file list and recent files, and the Problems of this computer's language servers, were shared by
  workspaces with the same path on different machines.
- The editor and the sidebar took a machine that was away or busy for a folder outside any project. The Files panel
  now says why it shows no tree and asks again every 5 seconds, as the editor does; Quick Open says why it cannot open.
- References opened the same path on this computer when the space of another machine was closed.
- The Files tree stopped following changes after a switch between two spaces on the same folder, and its Git
  markers could stay empty after a switch between spaces.
- git on a Mac without its own ran without the release's git in `PATH` in the Files panel.
- "Open without ws" on another machine gave Herdr a folder relative to that machine's home.
- ✦ Generate on another machine passed the default agent of this computer even when that machine lacks it.
- Activity: "By space" merged spaces of one name on different machines; agents and today's times now name the
  machine.
- Limits: after a new sign-in, a failed read showed the last account's numbers as the new one's.
- A release that lost one of its programs, here or on a machine (a rebuilt one too), is installed again.
- `install -on` left the release on the machine without its `SHA256SUMS`, so that machine could not install it on
  others.
- `install` refuses before any change when `~/.local/bin` cannot take the links; it used to switch the release
  first and leave the links half made.

## [0.8.1] - 2026-12-11

### Added

- Code editor: images in the Markdown preview. A line of nothing but images (`![alt](src)`) shows them, no wider
  than the column; a click opens the image as its link would. A path counts from the document's folder and is
  read from the document's machine, up to 5 MB; a web address shows as a link and is not fetched. Opening the
  preview again reads the images anew. An image inside text, a quote, a list or a link stays as text.

## [0.8.0] - 2026-12-11

### Added

- Plan limits of OpenCode: OpenCode Go (`5h`, `7d`, month) and the GLM Coding Plan of z.ai or BigModel (`5h`, `7d`,
  MCP), read with the sign-ins OpenCode keeps in `opencode.db` (or `auth.json`), read-only.
- `herdr-agents limits detect`: the agents `herdr-agents` can ask and whether each keeps a sign-in with plan limits
  here, without the network.

### Changed

- The Limits block shows the agents signed in on this computer instead of Claude Code and Codex always. A
  switch in **Agents settings → Usage** turns an agent on or off; only a switch that differs from the sign-in is
  saved, in `agents.limits.settings` (the choices in `agents.usage` are not read: they named every provider).
  An agent without a plan that has limits is left out of the block. Names, icons and chart colors come from
  Herdr's agents, not a list in the mod.
- `herdr-agents limits` needs `-providers`; the CLIs offer API 7.

## [0.7.0] - 2026-12-11

### Added

- Code editor: Mermaid diagrams in the Markdown preview. A ` ```mermaid ` block shows as its diagram in the
  theme's light or dark look; a diagram with an error shows the error above its code. The renderer,
  [merman](https://github.com/Latias94/merman), is a package installed on demand (**Install merman** under a
  diagram, or `herdr-tools lsp install merman`), without Node.
- Code editor: a diagram opens on the whole window (a button on hover, or a double click): fit, zoom around the
  pointer up to 800% (⌘ with the wheel, a pinch, ⌘= / ⌘- / ⌘0 / ⌘1), move with the wheel or a drag; the part on
  screen is drawn sharp at the zoom once a gesture stops. **Open in Browser** shows it with its text as text, to
  select and find.
- Code editor: the Markdown preview is a centered page or the pane's full width, switched by a toolbar button,
  the context menu or "Code: Toggle Markdown Full Width", and kept for every preview.
- `herdr-tools diagram` renders a Mermaid diagram to SVG: on stdout, or written whole to a file (`-out`);
  `-browser` makes an HTML page with the text as text; `-png` a sharp PNG of it or of a region (`-region`, `-px`,
  `-max`).
- English documentation as the source of truth, with Russian translations in `*.ru.md`.
- Getting started, how-to guides, concepts, troubleshooting and a glossary.
- `CONTRIBUTING.md`, `SECURITY.md`, issue templates.
- `make release` and `make publish` require this changelog's section for the version and use it as the release notes.
- Code editor: a toolbar above the file with Go Back and Go Forward, word wrap and the Markdown preview toggle.
- Code editor: the Markdown preview toggle in the context menu and in the palette ("Code: Toggle Markdown Preview").

### Changed

- The CLIs offer API 6 (`herdr-tools diagram`): mods of this release install it over an older one.
- `herdr-tools lsp install` brings the Node runtime only with a package that runs in the language-server daemon.
- Code editor: the status bar under the file fits its width: a narrow bar hides the line ending first, then
  indentation, language, Ln/Col. A Markdown preview shows no Ln/Col, indentation or line ending.
- Code editor: navigation moved from the status bar to the toolbar.

### Removed

- Code editor: the "Preview" tag of a preview tab. Next to the Markdown preview toggle it read as a second
  toggle that did nothing; an edit, a second click, Enter or ⌘K Enter keep a preview tab, as before.

### Fixed

- Code editor: an image fits the pane at any zoom; it was measured in window pixels and overflowed above 100%.
- Code editor: the message under the cursor is the line's most severe diagnostic, not the first one listed.

## [0.6.0] - 2026-12-11

The first public release: herdr-tools as a Herdr gallery entry.

### Added

- The `herdr-ws` layout with six mods: `code`, `ws-git`, `herdr-agents`, `sheet-side-ws`, `sheet-tabs-ws`,
  `new-menu-ws`.
- The mods install the pinned release from GitHub Releases on first start and check it by SHA-256; on a Mac
  without git the release brings git (dugite-native); spaces on other machines get the release through `hc`.
- `ws`: monorepo and multi-repo projects, tasks with a worktree in every repository, `ws check` and `ws fix`,
  `ws repo origin`, `ws message` for commit messages from the project's agent.
- The Repos panel: status, stage, commit, history with a graph, branches, tags; a file's diff opens in a
  reusable tab of the space.
- The code editor: files as Herdr tabs, search, Quick Open, language servers on demand.
- Agents settings, plan limits of Claude Code and Codex, the agent activity dashboard.

[Unreleased]: https://github.com/antaresgdf/herdr-tools/compare/v0.9.1...HEAD
[0.9.1]: https://github.com/antaresgdf/herdr-tools/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/antaresgdf/herdr-tools/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/antaresgdf/herdr-tools/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/antaresgdf/herdr-tools/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/antaresgdf/herdr-tools/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/antaresgdf/herdr-tools/releases/tag/v0.6.0
