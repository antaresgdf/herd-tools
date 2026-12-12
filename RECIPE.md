# Herdr + ws

Herdr as a place to work on code with agents: a sidebar that groups spaces by
`ws` project and task, a code editor whose files open as Herdr tabs beside the
terminals and agents, a Repos panel that stages, commits and shows history and
diffs without a terminal, and plan limits and token use of Claude Code and Codex.
A `ws` task is a branch with its own worktree in every repository of a project,
and its own space with an agent in it.

![Herdr + ws](preview.png)

## What you see

- **Sidebar, left, 268px** (`sheet-side-ws`, a fork of Herdr's `sheet-side`):
  the top bar (46px), then Spaces grouped by ws project, each project's tasks
  under it with a branch mark, and Agents below; under them a 60px strip of
  plan limits (`herdr-agents`, view `usage`) and the 32px footer.
- **Tab row, 46px:** Herdr's tabs (`sheet-tabs-ws`, a clone of `sheet-tabs`), then
  a **Files** button (`code`) and a **Repos** button (`ws-git`), each sized to fit.
- **The sheet:** the active tab's panes with 8px margins, and on the right a
  368px panel column that stacks the Files panel (`code`) and the Repos panel
  (`ws-git`); the buttons show and hide it.
- **Files panel:** Files (tree with git status colors), Search (ripgrep),
  Problems and References from language servers.
- **Editor tabs:** each open file is a Herdr tab with the `code` mod as its only
  pane: syntax colors, find and replace, Quick Open (⌘P), go to definition,
  references, rename, Markdown preview, images.
- **Repos panel:** `ws status` of the focused space's project or task: each
  repository with branch, ahead and behind, changes; Fetch, Pull, Push, History.
  A repository opens on Changes (stage, discard, commit, a generated commit
  message), History with its graph, Branches, Tags. A file's diff opens in a tab
  of the space, one diff tab per space.
- **Dialogs:** New task, Open task, New space, Repositories (add, clone, remove,
  check and fix a project), Agents settings.

## How it behaves

- Agent status (working, blocked, done, idle) shows in the sidebar's Agents list
  and on tabs as in Herdr's own layout.
- The first time a mod runs a CLI and finds it missing (or of another API), it
  installs the herdr-tools release named in its `release.js` from this
  repository's GitHub Releases, after checking SHA256SUMS against the SHA-256
  written there; Herdr's notifications say so. On a Mac without git of its own it
  links the release's git into `~/.local/bin`, and it puts `~/.local/bin` in the
  login shell's PATH (three marked lines in `~/.zprofile` or `~/.profile`) when
  that PATH lacks it; a notification then offers to restart Herdr.
- A space on another machine (`hc machine ls`) gets the same release there
  through `herdr-tools install -on`.
- The Repos panel refreshes every 10 seconds while shown; it keeps what it shows
  while a tab without a terminal (a file, a diff) has the keyboard.

## Built from

- Layout `layouts/herdr-ws.json`, a clone of Herdr's `main`: root row of
  `sidebar` (column) and `work` (column: `tabs-row`, `work-body` with the `main`
  tab block and the `panel` column whose `panel-body` stack holds `code` and
  `ws-git`).
- Mods: `code`, `ws-git`, `herdr-agents`, `sheet-side-ws`, `sheet-tabs-ws`,
  `new-menu-ws`; the shipped `sheet-pane` draws pane headers. Modules several
  mods share are copies of `shared/` (header line `// Generated from shared/…`).
- Programs the mods run: the herdr-tools release (`ws`, `herdr-agents`,
  `herdr-tools`, `rg`, the language-server daemon on Node), `git`, `sh`, `hc`,
  `open` or `xdg-open`. `herdr-agents` reads the Claude Code and Codex sign-ins
  to ask `api.anthropic.com` and `chatgpt.com` for plan limits, and model prices
  from `raw.githubusercontent.com`.
- `keys.json`: the editor's keys (`mod:code` section) and three global keys.

## Watch out

- The clones and forks of shipped mods (`sheet-side-ws`, `sheet-tabs-ws`,
  `new-menu-ws`) are made from Herdr 0.1.21's; another Herdr version may change
  the shipped mods they copy.
- Linux needs the system's git. macOS needs nothing: the release carries git
  2.56.1 (dugite-native, without Git Credential Manager), used only where the
  Mac has no git of its own.
- The CLIs come from GitHub Releases: a computer without access to github.com
  can install from a dist folder (`make install` in a checkout).
- A space on another machine (ssh) gets its language servers there, through a port
  forwarded on hc's ssh connection; one reached with `--via` gets editing, the tree
  and search.

## Done when

- `herdr-app check` passes for each of the six mods and `layout.switch
  {name: "herdr-ws"}` shows the sidebar, the tab row with Files and Repos, and the
  panel column.
- Within a minute of the first start, `herdr-tools doctor` reports the release
  and every CLI as ok.
- In a git checkout, Repos shows its branch; a click on a changed file opens its
  diff in a tab; ⌘P in an editor tab finds a file.
