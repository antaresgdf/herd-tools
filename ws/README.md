# ws

**English** | [Русский](README.ru.md)

Tasks in a git project: a task has a root and a branch with the task's name in every repository of the project.
This page is the reference; why it works this way is in [docs/concepts.md](../docs/concepts.md).
A project is one of two kinds.

Multi-repo — the root is not git; it holds clones of the repositories:

```
~/Work/DRAIK/              project root, .ws.json, repository clones
~/Work/DRAIK.tasks/<TASK>/ task root: worktrees of all repositories, links and copies of root files
```

Monorepo — the root is the main checkout of the only repository:

```
~/Work/app/                project root: the clone, .ws.json
~/Work/app.tasks/<TASK>/   task root: the repository's worktree on branch <TASK>
```

In a monorepo `.ws.json` and `.ws-task.json` are hidden through `$GIT_COMMON_DIR/info/exclude` (all worktrees
read it): `git status` does not show them. To share the config with your team, remove the `/.ws.json` line from
exclude and commit the file. In a monorepo you can omit the `-r` flag.

## Install

`ws` comes in the herdr-tools release the mods install (see [README](../README.md#install)): it is in
`${XDG_DATA_HOME:-~/.local/share}/herdr-tools/current/bin/`, with a link in `~/.local/bin/ws`.

## Project config `.ws.json`

```json
{
  "link": ["AGENTS.md", ".claude"],
  "copy": ["go.work", "go.work.sum"],
  "repos": {
    "drai-controller": {"url": "git@gitlab.example:draik/drai-controller.git"},
    "drai-front": {"url": "https://gitlab.example/draik/drai-front.git", "copy": [".env"], "setup": ["npm", "ci"]}
  }
}
```

- `link`: root files and folders the task root links to (shared instructions, skills).
- `copy`: root files each task gets its own copy of (tools change them).
- `repos`: the explicit list of the project's repositories, keyed by the clone's folder name in the root. A clone
  in the root that is not in the list is not part of the project: `ws repo ls` shows it as "not in the project".
- `repos.<repo>.url`: the repository's origin. `ws check` uses it to clone a missing clone and to recognize a
  renamed one.
- `repos.<repo>.copy`: git-ignored files of the repository that a worktree needs.
- `repos.<repo>.setup`: a command for a new worktree (install dependencies, generate code).

A monorepo config is one `root` key with the same fields as `repos.<repo>`; `repos`, `link` and `copy` do not
go with it. `copy` holds paths inside the repository, nested ones too (`apps/web/.env.local`):

```json
{"root": {"url": "git@github.com:acme/app.git", "setup": ["pnpm", "install", "--frozen-lockfile"], "copy": [".env", "apps/web/.env.local"]}}
```

- `agents`: the project's agents — `task` (starts in the space of a new task) and `commit` (writes commit
  messages). A profile: `agent` (a key as in Herdr: `claude`, `codex`…), `model`, `effort`; empty means the
  agent's own default. Only agents from `ws agent ls` (Claude Code, Codex) understand model and effort; others
  start as they are.

```json
"agents": {
  "task":   {"agent": "claude", "model": "opus", "effort": "high"},
  "commit": {"agent": "claude", "model": "sonnet", "effort": "low"}
}
```

`ws init` and `ws repo` write the config atomically and under a root lock, so two edits do not overwrite each other.

## New project

`ws -C DIR init -dry-run` only looks and reports what the folder is:

| `kind` | What it is | What `ws init` does |
|---|---|---|
| `project` | already a project or a task | nothing |
| `repo` | a git clone; `mono` — its repository, when the folder is the top of a main checkout | a monorepo project; otherwise `note` explains the refusal (a folder inside a clone, a linked worktree, a submodule) |
| `repos` | a folder with clones and no `.ws.json` | a multi-repo project |
| `folder` | none of these | — (`-create`) |
| `missing` | the folder does not exist | — (`-create` creates it) |

For each repository the report proposes `setup` from the lock file (`package-lock.json` → `npm ci`,
`pnpm-lock.yaml`, `yarn.lock`, `bun.lock`, `uv.lock`) and `copy` — git-ignored `.env`, `.env.*`, `.envrc` in any
folder that is not ignored (`node_modules/` is not walked). For `repos` also `link` candidates (`AGENTS.md`,
`CLAUDE.md`, `.claude`, `.agents`, `.codex`, `.cursor`, `.mcp.json`) and root `copy` candidates (`go.work`, `go.work.sum`).

`ws -C DIR init` writes `.ws.json` with everything it found; `-config JSON` — with what you chose. It refuses
when a config already exists.

A new project in a folder without git (or one that does not exist):

```sh
ws -C ~/Work/app init -create mono -first-commit                  # git init
ws -C ~/Work/app init -create mono -clone git@host:g/app.git      # clone into the folder itself
ws -C ~/Work/prj init -create multi -clone URL -clone URL -new tools -first-commit
```

`-first-commit` gives new repositories without commits an empty first commit (`Initial commit`): tasks branch
from a commit. `init -create` is all or nothing: on failure it removes what it did.

## A repository without commits or without origin

- No commits is a normal starting state, not an error: `ws check` says nothing about it, `ws repo ls` and
  `ws status` mark it `unborn`. `status`, `changes`, `stage`, `unstage`, `commit`, `branches`, `log` work (the
  history is empty, the first commit is made as usual). A new task refuses with an `unborn` problem: the branches
  of parallel tasks without a common commit cannot be merged. Better commit your files;
  `ws repo first-commit NAME` makes an empty first commit on the current branch (`git commit-tree` +
  `update-ref`): the index and the working files do not change.
- No origin or an empty origin: the tasks' base is the current branch of the main clone. `fetch`, `pull` and
  `push` skip a repository without origin (`no origin`). With an empty origin the first `ws push` sends all
  commits, sets upstream and asks origin for its default branch (`git remote set-head origin --auto`). If origin
  does not know it (a branch other than the main one was pushed first), push reports that new tasks have no base
  until the main branch is pushed.
- `ws repo origin NAME URL` adds or changes origin.

## Project repositories

| Command | What it does |
|---|---|
| `ws repo ls` | The project's repositories (URL, in JSON also the clone's `origin`, setup, tasks with their worktrees, `missing` — no clone) and clones outside the project |
| `ws repo add NAME` | Adds a root clone to the project, takes the URL from origin. `-setup '["npm","ci"]'`, `-copy '[".env"]'` |
| `ws repo clone URL [NAME]` | Clones into the root and adds. Checks the settings before cloning |
| `ws repo new NAME` | A new empty repository in the root (`git init`), added. `-first-commit` — an empty first commit |
| `ws repo first-commit NAME` | An empty first commit for a repository without commits; the index and files do not change |
| `ws repo agents` | Shows the project's agents; `-task JSON`, `-commit JSON` change a profile, `null` removes it |
| `ws repo origin NAME URL` | Sets origin (`git remote add` or `set-url`) and writes the URL to `.ws.json`. First `git ls-remote URL`: an unreachable URL changes nothing. The old origin's branches are deleted; if the new one has branches — `fetch` and `remote set-head origin --auto`. Tasks see the new origin at once: all worktrees share the remote |
| `ws repo set NAME` | Changes `-setup` (`[]` removes it) and `-copy` |
| `ws repo rm NAME` | Removes from the project; the folder stays. `-dry-run`, `-json` |

In a monorepo only `ls`, `set`, `origin`, `first-commit` and `agents` work: the project's repository is the root itself.

`ws repo rm` does not choose for you what to do with tasks that have a worktree of the repository:
without `-tasks` it refuses with `needs_choice: true`.

- `-tasks keep` — the tasks keep their worktrees until they are removed; `ws check` shows them as `retired`.
- `-tasks remove` — the worktrees are removed now; refuses if any of them has changes or unpushed commits.
  A task branch with commits stays in the clone.
- `-trash` — the clone's folder goes to the Trash (macOS — through Foundation, as Finder does; Linux — by the
  freedesktop.org spec, as file managers do). Refuses while tasks keep worktrees, or the clone has changes, a
  stash or commits on local branches that no remote has.

## Agents and commit messages

| Command | What it does |
|---|---|
| `ws agent ls [-json]` | Agents whose model and effort flags `ws` knows, with model and level suggestions |
| `ws agent argv -agent K [-model M] [-effort E] -- RUN...` | `RUN` (Herdr's launch command for the agent) with model and effort flags, JSON |
| `ws message -r REPO [-hint TEXT] [-json]` | A commit message for the staged changes from the project's agent. Commits nothing |

`ws message` picks the agent like this: `-agent` (and `-model`, `-effort`), otherwise `agents.commit`, otherwise
`agents.task` with effort `low`, otherwise `-default-agent` (the mod passes the default agent from Agents
settings). The agent sees the rules (imperative subject, a blank line, a body with what and why), the branch, the
author's hint, the last 20 commit subjects (the format carries over: `feat:`, a ticket number, the language),
`.gitmessage`, `commitlint` and `commit.template`, the list of staged files and the staged diff up to 60 KB. The
agent runs in the user's login shell (as Herdr does), without tools and without saving the session: Claude Code —
`claude -p --tools "" --no-session-persistence --output-format json --system-prompt …`, Codex —
`codex exec --ephemeral --sandbox read-only -o FILE`. Timeout — `-timeout` (2 minutes). The diff goes to the
selected agent's provider.

`herdr-tools doctor` checks that the `--help` of the installed agents names the flags `ws` passes.

## Check and fix

`ws check` compares three layers: the wanted (`.ws.json`), the recorded (the tasks' `.ws-task.json`) and the
actual (folders and `git worktree list`). It only reads and does not use the network. A finding has an `id` and,
when it can be fixed without losing work, a `fix`. Fixes that would delete work are not offered.

| Finding | When | Fix |
|---|---|---|
| `missing-clone` | a clone from `.ws.json` is not on disk | a clone with the same URL under another name → rename it in the project and tasks (`git worktree repair` + `move`); otherwise clone by `url`; without `url` — by hand |
| `moved-project` | a task remembers an old project root | record the new root, `git worktree repair` |
| `incomplete` | a task lacks worktrees, links or copies from the config | `ws up TASK` |
| `unregistered` | git does not know the task's worktree (the folder was moved by hand) | `git worktree repair` |
| `retired` | a task keeps a repository that is not in the project | delete the worktree if it holds no work; the branch stays |
| `stale-link` | a task's link to a root entry that is no longer in `link` | delete the link |
| `stale-record` | git remembers a worktree in a task folder that does not exist | `git worktree prune` |
| `setup-changed` | the worktree's last successful `setup` is not the one in `.ws.json` now (or none: `ws up --no-setup`, a failure) | run the current `setup`; if it was removed from the config — only forget the old one |
| `origin-differs` | the main clone's origin differs from `url` in `.ws.json` (`.git` and a trailing `/` do not matter) | with an origin — write its URL to `.ws.json` (fetch and push use it); without one — `ws repo origin` with the URL from `.ws.json` |
| `task-problem`, `invalid-task` | anything else that blocks `ws up` | by hand |

`.ws-task.json` (version 2) keeps for each worktree the `setup` that last ran without an error: `ws up` and the
`setup-changed` fix write it. A failed `setup` is not recorded. `ws` does not read version 1 files.

`ws fix ID...` applies the fixes in order, checking the project again each time, and stops at the first error.
`ws fix -all` applies every offered fix.

## Commands

| Command | What it does |
|---|---|
| `ws up [TASK]` | Creates a task or checks and completes an existing one. Checks everything first; on any problem changes nothing. On failure rolls back what this run did. `--dry-run`, `--base REF`, `--setup`, `--no-setup`, `--json` |
| `ws rm TASK` | Removes the task root and worktrees. Refuses on changes, untracked files, unpushed commits and someone else's files (`--force`). `--delete-branches` deletes only branches merged into the base. `--dry-run` only checks; `--json` prints the check and the result, and problems with `forceable: true` are those `--force` lifts |
| `ws ls` | The project's tasks and their state |
| `ws where` | The project and task a folder is in. Reads only `ws` files, runs no git. `--json`: `{project, root, task, dir}`, outside a project — `null` with code 0 |
| `ws status` | Branch, behind the base and upstream, unpushed commits, changes for each repository |
| `ws fetch` / `ws pull` | `fetch origin` / `pull --ff-only` in all repositories |
| `ws push` | Pushes only repositories with new commits; the first push sets upstream. `--dry-run` |
| `ws exec -- CMD` | A command in each repository |
| `ws log` | Commits of all repositories in one timeline by commit time, or of one repository (`-r REPO`). `-range all\|task\|incoming`, `-n 100`, `--json`. `more: true` — there are more, repeat with a larger `-n` |
| `ws show -r REPO COMMIT` | Author, message and files of a commit with `+/-`; a merge — against its first parent. `--json` |
| `ws diff -r REPO COMMIT PATH` | A file's diff in a commit: at most 1500 lines of 4000 bytes. `-staged PATH` / `-worktree PATH` — an uncommitted change. `--json` |
| `ws changes -r REPO` | Staged, unstaged and untracked files of a repository. `--json` |
| `ws stage` / `ws unstage -r REPO PATH...` | Stage and unstage files; `-all` — all of them. Paths are literal: `*.go` is a file, not a pattern |
| `ws discard -r REPO PATH...` | Reverts unstaged changes to the index; untracked files are deleted. Staged changes stay |
| `ws commit -r REPO -m MSG` | Commits the staged changes |
| `ws branches -r REPO` | Origin and branches, local and remote: upstream, ↑/↓, where checked out. `--json`: `{repo, origin, branches}` |
| `ws switch -r REPO BRANCH` | Switches the project's main clone; `origin/x` creates a local `x` with upstream. Refuses with changes in tracked files and in a task: a task is one branch in all repositories |
| `ws tags -r REPO` | Tags, newest first. `--json` |
| `ws trash PATH...` | Moves paths to the system Trash (macOS — Foundation through `osascript`, Linux — the freedesktop.org spec, without `gio`) |
| `ws version [-json]` | The version and the API `ws` gives the mods |
| `ws tag -r REPO -m MSG NAME [COMMIT]` | An annotated tag. `-push NAME` — send one tag to origin; `-d [-remote] NAME` — delete (with `-remote`, on origin first) |

Flags go before the arguments: `ws up --base main PRJ-1` works, `ws up PRJ-1 --base main` does not.

`status`, `fetch`, `pull`, `push`, `exec`, `log`, `show`, `diff` work on the current task, on the task from
`-t TASK`, or on the main clones when run in the project root. A new task's branches are created from
`origin/HEAD` without upstream: the first `ws push` creates the branch on origin. If origin has no branches (there
is none or it is empty), the base is the main clone's current branch; if it has branches but `origin/HEAD` is not
set, `ws up` refuses with the hint `git remote set-head origin --auto`, and `ws status` in the root shows it in
`base_error`.

Unpushed commits (`unpushed`, `↑` in `ws log`) are HEAD commits that upstream lacks, or, without upstream, that no
origin branch has. `ws status --json` has `unborn` (no commits) and `local` (no origin).

`ws log -r REPO -graph` adds a graph line to each commit (branch columns and lines to the parents), `-branches` —
all branches, remote branches and tags, not just HEAD.

`ws log` ranges: `all` — everything from HEAD; `task` — commits over the base; `incoming` — commits of upstream
and the base that HEAD lacks. The `unpushed` mark is what `ws push` will send. Reading the history takes no git
locks (`--no-optional-locks`) and does not depend on the user's output settings.

## herdr-agents

The module's second command, for the [`herdr-agents`](../docs/agents.md) mod. Prints JSON.

| Command | What it does |
|---|---|
| `herdr-agents limits detect` | The agents it can ask (`claude`, `codex`, `opencode`) and whether each keeps a sign-in with plan limits here; no network |
| `herdr-agents limits -providers LIST` | Plan limits: windows (`5h`, `7d`…), percentage, reset time. The agents' tokens are only read; a provider error is the report's `code` field, not the exit code |
| `herdr-agents tokens [-days 90] [-cost=false]` | Claude Code and Codex tokens by day, model and folder from the transcripts, with an incremental cache; cost at LiteLLM prices |
| `herdr-agents skills status -agents claude,codex` | The agents' skills folders and the state of `herdr-app`, `herdr-core` in them |
| `herdr-agents skills install -skill NAME -target ID [-force]` | Its own copy in folder `ID` (`agents` — `~/.agents/skills`, otherwise the agent's folder); other folders do not change. An old Herdr copy goes to the Trash; someone else's (and any link) is replaced only with `-force` |
| `herdr-agents skills remove -skill NAME -target ID` | The Herdr copy in folder `ID` goes to the Trash; someone else's is not touched |

## Development

```sh
make lint   # gofmt, go vet
make test   # go test -race
make build  # ws, herdr-agents and herdr-tools into bin/ for this computer
```

`make dist` at the repository root builds the releases (`tools/dist.mjs`): `CGO_ENABLED=0`, the version from
`VERSION` through `-ldflags -X herdr-tools/ws/internal/version.Version=…`.

## herdr-tools

The release installer and the launcher of the `code` mod's language servers. Exit codes: 0; 1 — error;
2 — usage; 3 — an LSP package is not installed.

| Command | What it does |
|---|---|
| `herdr-tools install -from DIR [-source DIST\|URL]` | Installs a release from a folder (the mods' install script, `shared/bootstrap.js`, does this): links in `~/.local/bin`, `git` on a Mac without its own, `~/.local/bin` in the login shell's `PATH` when it is not there. Someone else's file with the same name in `~/.local/bin` — refusal without changes |
| `herdr-tools install -on MACHINE` | The release in use onto a machine from `hc machine ls`: the archive for its platform from the release's source, checked against its `SHA256SUMS` here and there, sent in parts through `hc exec` into a folder of its own, then `install -keep-newer` there. A machine that has that build (`versions/V/.archive-sha256`) gets nothing; one install to a machine at a time from here |
| `herdr-tools install -from DIR -keep-newer` | As `-from`, but a newer release in use stays: this one goes beside it, marked used (`versions/V/.used`) |
| `herdr-tools doctor [-json] [-on MACHINE]` | Checks the install, here or on the machine (with the release in use here, the one the mods run there); code 1 on a problem |
| `herdr-tools uninstall [-version V] [-on MACHINE]` | Removes its links, its lines in the login shell profile and the data folder; remove the mods and layout in Herdr. `-version`: only that release, one not in use. `-on`: on the machine, with the release in use there (`-version` needs one that knows it: this release or a newer one) |
| `herdr-tools lsp ensure\|stop\|status` | The language-server daemon on Node from the packages |
| `herdr-tools lsp install [-source S] NAME...` | LSP packages from the release's source (or S, a folder or https URL) with a SHA-256 check; Node comes with the first one. `-missing`: the archives it would bring (JSON) |
| `herdr-tools lsp install -on MACHINE NAME...` | The packages on a machine, for the release in use here: the machine fetches them from an https source; from a folder source this computer sends the archives the machine lacks (the folder must hold its platform). Code 6 — the release in use here is not on the machine |
| `herdr-tools lsp ls` | The release's packages and whether they are installed |
| `herdr-tools lsp remote -on MACHINE` | The language-server daemon of a machine: started there in a terminal of hc (`herdr-lspd-<version>`, the release in use here) when none runs, reached through a port forwarded on hc's ssh connection (`ssh -S … -O forward`, checked by the daemon's `/id`, a hash of its token); prints the local port and token. Codes: 3 — Node or servers not installed there, 5 — no ssh connection (`--via`), 6 — the release in use here is not on the machine |
| `herdr-tools unlock [KEY]`, `unlock -on MACHINE [KEY]` | Adds an SSH key to the agent: the passphrase on stdin, or with `-on` through one loopback connection whose port and token it prints (the mods' dialog). It is never in a file or an argument |
| `herdr-tools fs read\|stat\|ls\|write` | The editor's file access on another machine: a text file with its stamp (size, mtime, inode, ctime), stamps, a folder's sub-folders, a write that lands whole, only over the file last read (code 4 otherwise) and only when `-size N` bytes came |
| `herdr-tools version` | Version and API, JSON |
