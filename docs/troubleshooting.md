# Troubleshooting

**English** | [Русский](troubleshooting.ru.md)

Start with the check of the install:

```sh
herdr-tools doctor
```

Each line is `ok` or `FAIL`, a check name and a detail. The sections below follow the check names, then the
problems you can meet in the window.

## `herdr-tools doctor`

| Check | `FAIL` means | Do |
|---|---|---|
| `state`, `release` | the release is not installed, or another one is | restart Herdr: the mods install the release their `release.js` names; watch the notifications |
| `ws`, `herdr-agents` | the CLI does not run, or its version or API differs from the release | same as above; an update of the mods without a restart can cause it |
| `rg` | ripgrep of the release does not run | install the release again (restart Herdr) |
| `git` | no `git` on `PATH` | Linux: install git (`sudo apt install git`); macOS: restart Herdr, the release brings git |
| `link <name>` | a link in `~/.local/bin` is missing or points outside the release | restart Herdr; if `~/.local/bin` holds someone else's file with that name, remove or rename it first |
| `login PATH` | the login shell's `PATH` lacks `~/.local/bin` | restart Herdr so the install adds it; for fish run `fish_add_path ~/.local/bin` |
| `lsp` | the language-server packages cannot be listed | install the release again |

## `ws: command not found` in a Herdr terminal

Herdr reads the login shell's `PATH` when it starts. After the first install, restart Herdr (the notification has
a button). In a terminal outside Herdr, open a new login shell. fish is not edited by the install: run
`fish_add_path ~/.local/bin` once.

## macOS asks to install Command Line Tools

`/usr/bin/git` asks this when Command Line Tools are not installed. You can decline: the release brings its own
git and links it into `~/.local/bin`, which the install puts before `/usr/bin`. Restart Herdr after the install
so the terminals find it.

## git asks for a password on HTTPS

The release's git for macOS has no credential manager. Use SSH addresses (`git@github.com:…`), or let `gh` handle
HTTPS: `gh auth setup-git`.

## No access to github.com

The mods download the release from GitHub Releases. On a computer without access:

1. On another computer, download the release's archive for this platform and `SHA256SUMS` into one folder.
2. Copy the folder and a checkout of this repository over.
3. In the checkout, install from the folder the same way the mods do:

   ```sh
   node tools/bootstrap.mjs /path/to/folder
   ```

The folder becomes the source of on-demand packages too: copy into it the packages of the release that you need
(language servers, `herdr-tools-lsp-merman-…` for diagrams).

`make install` in a checkout builds this computer's release from source and installs it (needs Go and Node).

## A new task refuses

| Message mentions | Cause | Do |
|---|---|---|
| `unborn` | a repository has no commits: tasks need a common commit to branch from | commit your files, or **Empty first commit** in Repositories (`ws repo first-commit NAME`) |
| `origin/HEAD` | origin has branches but no default branch is known | `git remote set-head origin --auto` in that repository |
| a task that exists | the name is taken | use **Open task…** |
| a problem list | `ws up` checks everything first and changes nothing on a problem | fix what it lists, or run `ws check` |

If `setup` fails, the worktree stays and the space opens: fix the cause and run `ws up --setup TASK`, or let the
`setup-changed` finding of `ws check` run it again.

## The Repos panel shows `no base`, `local` or `no commits`

- `no commits` — the repository has no commits yet. It is a state, not an error; tasks need a first commit.
- `local` — no origin: fetch, pull and push skip the repository. Add one on the **Branches** tab.
- `no base` — the base cannot be found, usually because `origin/HEAD` is not set:
  `git remote set-head origin --auto`.

## `ws rm` or Remove task refuses

It refuses while something would be lost: changes, untracked files, unpushed commits. Commit and push, or
read the list and click **Remove anyway** (`ws rm --force`). Problems that `--force` does not lift (someone
else's files in the task folder, a locked worktree) need a fix by hand.

## The sidebar does not group spaces

The sidebar asks `ws where` on the space's machine. If `ws` is not installed there, the spaces stay ungrouped:
run `herdr-tools install -on <machine>`. A space groups by the folder of its first terminal: `cd` into the
project in that terminal, or open the space in the project folder.

## `⚠ N` next to a project

`ws check` found `N` differences between `.ws.json`, the tasks and the disk. Click the pencil to see them, with a
fix for each one that loses no work. The finding table is in the [ws reference](../ws/README.md#check-and-fix).

## ✦ Generate fails

- No commit agent: set one in **Repositories → Agents**, or set a default agent in Agents settings.
- The agent is not signed in or not on `PATH`: run it once in a terminal.
- The agent's CLI changed its flags: `herdr-tools doctor` checks that the installed agents name the flags `ws`
  passes.
- The agent does not answer within 2 minutes: pick a faster model for commit messages.

## Limits show an error or nothing

- The agent is not signed in on this computer, or its token expired. `herdr-agents` only reads tokens and never
  refreshes them: run the agent once so it refreshes its own sign-in.
- An agent is missing from the block: only agents signed in here are on by default. Turn it on in
  **Agents settings → Usage**; `herdr-agents limits detect` shows what was found.
- OpenCode shows "Sign-in refused": the provider refused the key OpenCode keeps (`opencode auth login` again).
- After a refusal (`429`, network) the block waits longer each time, up to an hour, and respects `Retry-After`.
- Run the request by hand to see the provider's answer:

  ```sh
  herdr-agents limits -providers claude,codex,opencode
  ```

## A language server does not start

- The status bar shows **LSP: install …**: the package is not installed; click it.
- See the daemon and the servers: `herdr-tools lsp status`.
- Read the log: `~/.local/state/herdr-tools/lspd.log` (or `$XDG_STATE_HOME/herdr-tools/lspd.log`).
- Restart the daemon: `herdr-tools lsp stop`; the editor starts it again.
- A server that crashed five times in 3 minutes stays `failed` until the daemon restarts.
- In a space on another machine there are no language servers.

## A diagram does not show

- The block shows its code and **Install merman**: the renderer is not installed; click the button.
- The block shows its code and **Diagram error: …**: merman cannot read the diagram. Check it from a terminal:
  `herdr-tools diagram 'flowchart LR; A-->B'`.
- A diagram is too small to read: point at it and click **Full Screen** (or double-click it), or switch the
  preview to full width; full screen zooms up to 800%.
- On Linux an error about `GLIBC_2.39` means the system is older than merman's build needs (Ubuntu 24.04,
  Debian 13); an error about fonts means Fontconfig finds no system font.

## After a Herdr update

Agents settings shows a warning when Herdr changed the shipped mods that the layout's clones copy. The layout
keeps working with the old copies. A new herdr-tools release brings updated clones; in a checkout,
`make sync-upstream` makes them (see [clones](agents.md#clones-of-shipped-mods)).

## Still stuck

Open an [issue](https://github.com/antaresgdf/herdr-tools/issues/new/choose) with the output of
`herdr-tools doctor` and `ws version -json`, your OS and the Herdr version.
