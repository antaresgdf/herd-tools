# Getting started

**English** | [Русский](getting-started.ru.md)

This tutorial takes one change from an empty task to a pushed commit. It takes about ten minutes. You need
Herdr with herdr-tools installed (see [Install](../README.md#install)) and a git repository you can push to.

## 1. Check the install

After you add the layout, Herdr shows a notification when the release is installed. If it offers to restart
Herdr, restart it: until then the terminals do not see `ws`.

Open a terminal in Herdr and run:

```sh
herdr-tools doctor
```

Every line should say `ok`. If one does not, see [Troubleshooting](troubleshooting.md).

## 2. Make a project

1. Click **+** in the Spaces header of the sidebar (or run "ws: New space…" from the palette).
2. Put the path of your repository in the folder field, for example `~/Work/shop`, and press Enter.
3. `ws` sees a git clone and shows the **monorepo project** step. It proposes a `setup` command from the lock
   file (for example `npm ci`) and the ignored `.env` files that each task should get a copy of. Keep what fits.
4. Click **Create project**.

A space opens in the project root, and the sidebar shows the project as a group header.

A folder that holds several clones gives the **multi-repo project** step instead: there you also pick which
clones join the project.

## 3. Choose the project's agents (optional)

1. Click the pencil next to the project in the sidebar. The **Repositories** dialog opens.
2. In the **Agents** section, set the agent, model and effort for **New tasks** (for example Claude Code,
   `opus`, `high`) and for **Commit messages** (for example Claude Code, `sonnet`, `low`).
3. Click **Save agents**.

Without this step, new tasks start the default agent from Agents settings.

## 4. Start a task

1. Click **+** in the tab row and pick **New task…** (or use the project space menu, or "ws: New task…").
2. Name the task, for example `PRJ-42`. Leave **Branch from** empty to branch from origin's default branch.
3. Check that the agent is the one you want, and click **Create task**.

`ws up` creates the `PRJ-42` branch and worktree in `~/Work/shop.tasks/PRJ-42/`, copies the `.env` files and
runs `setup`. Then the task's space opens with the agent in its first tab. The sidebar shows the task under
the project.

Give the agent the task, for example: "Add a `--version` flag to the CLI and a test for it."

## 5. Follow the agent

- The sidebar's Agents list shows the agent's status: working, blocked, done or idle.
- The Limits block under it shows how much of the plan's session and week is left.
- You can open other tasks in the meantime: each has its own folder, branch and space.

## 6. Review the change

1. Click **Repos** in the tab row. The panel lists the task's repositories with their changes.
2. Click the repository. Its **Changes** tab lists the changed files.
3. Click a file: its diff opens in a tab of the space. Click the next file: the same tab shows its diff.
4. To edit a file, press ⌘P in an editor tab (or click **Files**) and open it. Save with ⌘S.

## 7. Commit and push

1. Click **Stage all**.
2. Click **✦ Generate**. The commit agent writes a message in the style of the repository's history. Edit it if
   you need to.
3. Click **Commit** (or press ⌘↵).
4. Click **Push** in the panel. The first push creates the `PRJ-42` branch on origin.

Open a pull request as you usually do, for example with `gh pr create` in the task's terminal.

## 8. Finish the task

After the pull request is merged:

1. Click **Remove task…** in the Repos panel header.
2. Read the list: which worktrees go away, which spaces close, and whether anything would be lost.
3. Tick the box to delete branches already merged into the base, and confirm.

The task's folder, worktrees and spaces are gone; the project and its main checkout stay as they were.

## Next

- [How-to guides](how-to.md): share the config, add repositories, work on another machine.
- [Concepts](concepts.md): why tasks work this way.
- [Repos panel and dialogs](ws-git.md), [editor](code.md), [agents and limits](agents.md): every detail.
