# Changelog

All notable changes to herdr-tools. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/). `make release` and `make publish` refuse a
version without a section here, and the GitHub release takes its notes from that section.

## [Unreleased]

### Added

- English documentation as the source of truth, with Russian translations in `*.ru.md`.
- Getting started, how-to guides, concepts, troubleshooting and a glossary.
- `CONTRIBUTING.md`, `SECURITY.md`, issue templates.
- `make release` and `make publish` require this changelog's section for the version and use it as the release notes.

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

[Unreleased]: https://github.com/antaresgdf/herdr-tools/compare/v0.6.0...HEAD
[0.6.0]: https://github.com/antaresgdf/herdr-tools/releases/tag/v0.6.0
