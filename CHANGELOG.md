# Changelog

All notable changes to herdr-tools. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/). `make release` and `make publish` refuse a
version without a section here, and the GitHub release takes its notes from that section.

## [Unreleased]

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

[Unreleased]: https://github.com/antaresgdf/herdr-tools/compare/v0.8.1...HEAD
[0.8.1]: https://github.com/antaresgdf/herdr-tools/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/antaresgdf/herdr-tools/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/antaresgdf/herdr-tools/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/antaresgdf/herdr-tools/releases/tag/v0.6.0
