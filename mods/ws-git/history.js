// The screens the Repos panel opens over its repository list, without a
// terminal: ws reads and changes git; this module only draws and asks.
//
// Screens stack up; the arrow goes back one, and from the first it closes:
//   log     commits of every repository by commit time
//   repo    one repository: Changes, History (with its graph), Branches, Tags
//   commit  a commit with its files      → diff   one file of it
//   wdiff   an uncommitted change of one file, staged or not
import { div } from "gpui-kit";
import { v_flex, h_flex, v_virtual_list } from "gpui-base";
import { theme } from "herdr";
import { diffModel, diffView } from "./diff.js";
import { graphCell, graphWidth } from "./graph.js";
import { renderChanges, renderBranches, renderTags, tagForm } from "./repo.js";
import { button, iconButton, tabs, checkbox, spinner, note, fill, age, fullDate, plural, repoColor, statusColor, split, EDGE, ROW } from "./ui.js";

// A tab or icon button has 9 or 6 px before its text or glyph: padding the
// row by TAB_INSET or ICON_INSET puts that text on the EDGE.
const TAB_INSET = EDGE - 9, ICON_INSET = EDGE - 6;

const PAGE = 100; // commits per load; "Load more" asks for PAGE more
const COMMIT_ROW = 44;
const FILE_ROW = 26;

const RANGES = [
  { id: "task", label: "Task", hint: "No commits beyond the base yet." },
  { id: "all", label: "All", hint: "No commits yet: the first commit starts the history." },
  { id: "incoming", label: "Incoming", hint: "Nothing incoming. Fetch to check the remote." },
];

const REPO_TABS = [
  { id: "changes", label: "Changes" },
  { id: "history", label: "History" },
  { id: "branches", label: "Branches" },
  { id: "tags", label: "Tags" },
];

// The JSON each kind of data must have; anything else means an old ws.
const SHAPES = {
  log: (d) => Array.isArray(d?.commits),
  changes: (d) => Array.isArray(d?.files),
  branches: (d) => Array.isArray(d?.branches) && typeof d?.origin === "string",
  tags: Array.isArray,
  commit: (d) => Array.isArray(d?.files),
  diff: (d) => Array.isArray(d?.lines),
  wdiff: (d) => Array.isArray(d?.lines),
};

export class Nav {
  // dir: task or project root. inTask: dir is a task root.
  // ws(args, timeout?): runs ws in dir; resolves with its JSON, rejects with a message.
  // call(args, timeout): runs ws in dir; resolves with {ok, error}.
  // inputs: text states made in the panel's init {commit (a textarea), tagName, tagMessage, origin}.
  // close(cx): leaves the screens. first: the first screen.
  constructor({ dir, inTask, ws, call, inputs, close }, first, cx) {
    this.dir = dir;
    this.inTask = inTask;
    this.ws = ws;
    this.call = call;
    this.inputs = inputs;
    this.close = close;
    /** @type {((cx: any) => void) | null} the Changes tab's commit, for ⌘↵ in the message */
    this.commitNow = null;
    this.ranges = RANGES.filter((r) => inTask || r.id !== "task");
    this.stack = [];
    this.push(first, cx);
  }

  // log is a first screen with the commits of every repository.
  static log(inTask) {
    return { kind: "log", repo: null, range: inTask ? "task" : "all", limit: PAGE, graph: false, allRefs: false };
  }

  // repo is a first screen of one repository, on tab.
  static repo(repo, inTask, tab = "changes") {
    const history = { kind: "log", repo, range: inTask ? "task" : "all", limit: PAGE, graph: true, allRefs: false };
    return { kind: "repo", repo, tab, parts: { changes: { kind: "changes", repo }, history, branches: { kind: "branches", repo }, tags: { kind: "tags", repo } } };
  }

  top() {
    return this.stack.at(-1);
  }

  // part is what a screen shows and loads: a repo screen shows its tab.
  part(s) {
    return s.kind === "repo" ? s.parts[s.tab] : s;
  }

  push(screen, cx) {
    this.stack.push(screen);
    this.load(this.part(screen), cx);
    // The header names the branch, which the changes say.
    if (screen.kind === "repo" && screen.tab !== "changes") this.load(screen.parts.changes, cx);
  }

  back(cx) {
    if (this.stack.length === 1) this.close(cx);
    else this.stack.pop();
  }

  args(p) {
    const repo = p.repo ? ["-r", p.repo] : [];
    switch (p.kind) {
      case "log":
        return ["log", "--json", "-range", p.range, "-n", String(p.limit), ...repo, ...(p.graph ? ["-graph"] : []), ...(p.allRefs ? ["-branches"] : [])];
      case "changes": return ["changes", "--json", ...repo];
      case "branches": return ["branches", "--json", ...repo];
      case "tags": return ["tags", "--json", ...repo];
      case "commit": return ["show", "--json", ...repo, p.hash];
      case "diff": return ["diff", "--json", ...repo, p.hash, p.path];
      case "wdiff": return ["diff", "--json", ...repo, p.staged ? "-staged" : "-worktree", p.path];
    }
    throw new Error(`unknown screen ${p.kind}`);
  }

  // load reads a part's data; only its newest request lands. It runs during
  // render too, where cx.notify() is not allowed (cx.spawn starts the task at
  // once), so the event handlers that call it redraw.
  load(p, cx) {
    const seq = (p.seq = (p.seq ?? 0) + 1);
    p.loading = true;
    p.error = null;
    cx.spawn(async (cx) => {
      try {
        const data = await this.ws(this.args(p));
        if (seq !== p.seq) return;
        if (!SHAPES[p.kind](data)) throw new Error(`ws printed an unknown ${p.kind} format: install the herdr-tools release these mods came with`);
        p.data = data;
        if (p.kind === "diff" || p.kind === "wdiff") p.model = diffModel(data.lines);
      } catch (e) {
        if (seq !== p.seq) return;
        p.error = e.message;
      }
      p.loading = false;
      cx.notify();
    });
  }

  // act runs a ws command that changes the repository for part p, shows
  // that it runs, then reloads p and the loaded parts in also. done runs
  // after a success.
  act(p, label, args, cx, { timeout, also = [], done } = /** @type {{ timeout?: number, also?: any[], done?: () => void }} */ ({})) {
    if (p.busy) return;
    p.busy = label;
    p.error = null;
    cx.spawn(async (cx) => {
      const r = await this.call(args, timeout);
      p.busy = null;
      if (r.ok) done?.();
      for (const q of [p, ...also.filter((q) => q !== p && q.data !== undefined)]) this.load(q, cx);
      if (!r.ok) p.actError = r.error;
      else p.actError = null;
      cx.notify();
    });
  }

  render(cx) {
    const t = /** @type {Record<string, import("gpui-kit").Color>} */ (theme());
    const s = this.top();
    const p = this.part(s);
    let body;
    switch (s.kind) {
      case "log": body = this.renderLog(s, t, false); break;
      case "repo": body = this.renderRepo(s, t); break;
      case "commit": body = this.renderCommit(s, t); break;
      default: body = this.renderDiff(s, t);
    }
    const error = p.actError || p.error;
    return v_flex().id("ws-history").size_full().min_h(0).overflow_hidden().bg(t.surface).text_color(t.foreground).text_size(12.5)
      .child(this.header(s, p, t))
      .when(Boolean(error), (el) => el.child(div().px(EDGE).pb(6).role("alert").child(note(t, error, t.blocked))))
      .child(body);
  }

  header(s, p, t) {
    let title, subtitle;
    switch (s.kind) {
      case "log":
        title = "All repos";
        subtitle = "history by commit time";
        break;
      case "repo": {
        const changes = s.parts.changes.data;
        title = s.repo;
        subtitle = changes ? (changes.branch ? `on ${changes.branch}` : "detached HEAD") : "";
        break;
      }
      case "commit":
        title = s.data?.subject ?? s.hash.slice(0, 10);
        subtitle = `${s.repo} · ${s.hash.slice(0, 10)}`;
        break;
      default: {
        const [folder, name] = split(s.path);
        const old = s.data?.file?.old_path;
        const side = s.kind === "wdiff" ? (s.staged ? "staged" : "unstaged") : "";
        title = name;
        subtitle = [s.repo, side, old ? `${old} → ${s.path}` : folder].filter(Boolean).join(" · ");
      }
    }
    const busy = p.loading || Boolean(p.busy);
    return h_flex().flex_none().px(ICON_INSET).py(6).gap(6).items_center()
      .child(iconButton(t, "ws-back", "←", this.stack.length === 1 ? "Back to the repositories" : "Back", (_e, cx) => this.back(cx)))
      .child(v_flex().flex_1().min_w(0)
        .child(div().text_size(13).font_semibold().truncate().child(title))
        .child(div().text_size(11).text_color(t.dim).truncate().child(subtitle)))
      .when(busy, (el) => el.child(h_flex().gap(6).items_center().role("status").child(spinner(t))
        .when(Boolean(p.busy), (el) => el.child(note(t, p.busy, t.working)))))
      .child(iconButton(t, "ws-reload", "↻", "Refresh", (_e, cx) => this.load(p, cx), { disabled: busy }));
  }

  renderRepo(s, t) {
    const content = s.tab === "changes" ? renderChanges(this, s, t)
      : s.tab === "history" ? this.renderLog(s.parts.history, t, true)
      : s.tab === "branches" ? renderBranches(this, s, t)
      : renderTags(this, s, t);
    return v_flex().flex_1().min_h(0)
      .child(div().flex_none().px(TAB_INSET).pb(8).child(tabs(t, "ws-repo-tabs", REPO_TABS, s.tab, (id, cx) => {
        s.tab = id;
        const p = s.parts[id];
        if (p.data === undefined && !p.loading) this.load(p, cx);
      })))
      .child(content);
  }

  renderLog(s, t, inRepo) {
    const page = s.data;
    const commits = page?.commits ?? [];
    const more = Boolean(page?.more);
    const combined = !s.repo;
    const graphW = s.graph ? graphWidth(commits.map((c) => c.graph)) : 0;
    const pill = (r) => div().flex_none().px(5).rounded(4).text_size(10.5)
      .bg(r.kind === "tag" ? t.ansi3 + "33" : r.head ? t.accent + "44" : t.raised)
      .text_color(r.kind === "remote" ? t.dim : t.foreground)
      .child(r.kind === "tag" ? `tag ${r.name}` : r.name);
    // Rows of a virtual list take no handlers: the list's on_item_click gets the row's key.
    const row = (c) => h_flex().h(COMMIT_ROW).flex_none().pr(8).gap(6).items_center().rounded(6)
      .cursor_pointer().hover((st) => st.bg(t.hover))
      .when(s.graph && Boolean(c.graph), (el) => el.child(graphCell(c.graph, c.parents.length > 1, graphW, COMMIT_ROW, t)))
      .when(!s.graph, (el) => el.pl(ROW))
      .child(v_flex().flex_1().min_w(0).gap(2)
        .child(h_flex().gap(4).min_w(0)
          .when(c.unpushed, (el) => el.child(div().flex_none().text_color(t.working).child("↑")))
          .children((c.refs ?? []).map(pill))
          .child(div().min_w(0).truncate().text_color(c.parents.length > 1 ? t.dim : t.foreground).child(c.subject || "(no subject)")))
        .child(h_flex().gap(6).text_size(11).text_color(t.dim)
          .when(combined, (el) => el.child(div().flex_none().text_color(repoColor(c.repo, t)).child(c.repo)))
          .child(div().flex_none().child(c.hash.slice(0, 8)))
          .child(div().min_w(0).truncate().child(c.author_name))
          .child(div().flex_1())
          .child(div().flex_none().child(age(c.commit_time)))));
    const loadMore = () => h_flex().h(COMMIT_ROW).flex_none().items_center().justify_center().cursor_pointer()
      .child(h_flex().h(26).px(12).items_center().rounded(6).border_1().border_color(t.input).bg(t.raised)
        .text_size(12).hover((st) => st.bg(t.hover)).child(s.loading ? "Loading…" : "Load more"));
    const MORE = "\x00more"; // no repository key starts with NUL
    const click = (k, cx) => {
      if (k === MORE) {
        if (s.loading) return;
        s.limit += PAGE;
        this.load(s, cx);
      } else {
        const [repo, hash] = k.split("\x00");
        this.push({ kind: "commit", repo, hash }, cx);
      }
      cx.notify();
    };
    const id = `ws-log-${inRepo ? "repo" : "all"}`;
    const hint = RANGES.find((r) => r.id === s.range).hint;
    return v_flex().flex_1().min_h(0)
      .child(h_flex().flex_none().px(TAB_INSET).pb(8).gap(10).items_center()
        .child(tabs(t, `${id}-range`, this.ranges, s.range, (range, cx) => {
          s.range = range;
          s.limit = PAGE;
          s.allRefs = s.allRefs && range === "all";
          s.data = undefined;
          this.load(s, cx);
        }))
        .when(inRepo && s.range === "all", (el) => el.child(checkbox(t, "ws-all-branches", "All branches", s.allRefs, (value, cx) => {
          s.allRefs = value;
          s.limit = PAGE;
          this.load(s, cx);
        }))))
      .when(Boolean(page?.errors?.length), (el) => el.child(v_flex().flex_none().px(EDGE).pb(6).children(page.errors.map((e) =>
        div().text_size(11.5).text_color(t.blocked).truncate().child(`${e.repo}: ${e.error}`)))))
      .when(Boolean(page) && commits.length === 0, (el) => el.child(div().px(EDGE).child(note(t, hint, t.dim))))
      .child(fill(v_virtual_list(id, commits.length + (more ? 1 : 0), COMMIT_ROW,
        (i) => i < commits.length ? `${commits[i].repo}\x00${commits[i].hash}` : MORE,
        (range) => {
          const out = [];
          for (let i = range.start; i < range.end; i++) out.push(i < commits.length ? row(commits[i]) : loadMore());
          return out;
        }).on_item_click(click), id));
  }

  renderCommit(s, t) {
    const d = s.data;
    if (!d) return div().flex_1();
    const [, ...body] = d.message.split("\n");
    const text = body.join("\n").trim();
    const added = d.files.reduce((n, f) => n + f.added, 0), deleted = d.files.reduce((n, f) => n + f.deleted, 0);
    const row = (f) => {
      const [folder, name] = split(f.path);
      return h_flex().h(FILE_ROW).flex_none().px(ROW).gap(8).items_center().rounded(6)
        .cursor_pointer().hover((st) => st.bg(t.hover))
        .child(div().w(12).flex_none().text_size(11).text_color(statusColor(f.status, t)).child(f.status))
        .child(h_flex().flex_1().min_w(0)
          .child(div().min_w(0).truncate().text_color(t.dim).child(f.old_path ? `${f.old_path} → ` : folder))
          .child(div().flex_none().max_w(260).truncate().child(name)))
        .when(f.binary, (el) => el.child(div().text_size(11).text_color(t.dim).child("bin")))
        .when(f.added > 0, (el) => el.child(div().text_size(11).text_color(t.ansi2).child(`+${f.added}`)))
        .when(f.deleted > 0, (el) => el.child(div().text_size(11).text_color(t.ansi1).child(`−${f.deleted}`)));
    };
    const tagNames = (d.refs ?? []).filter((r) => r.kind === "tag").map((r) => r.name);
    return v_flex().flex_1().min_h(0)
      .child(v_flex().flex_none().px(EDGE).pb(8).gap(6)
        .child(h_flex().gap(4).text_size(11.5).text_color(t.dim)
          .child(div().child(`${d.author_name} <${d.author_email}> ·`))
          .child(div().id("ws-commit-date").tooltip(fullDate(d.author_time)).child(age(d.author_time))))
        .when(tagNames.length > 0, (el) => el.child(note(t, `Tags: ${tagNames.join(", ")}`, t.dim)))
        .when(d.parents.length > 1, (el) => el.child(note(t, `Merge: files compared with the first parent ${d.parent.slice(0, 8)}`, t.dim)))
        .when(Boolean(text), (el) => el.child(div().id("ws-commit-message").max_h(140).overflow_y_scroll()
          .text_size(12).text_color(t.muted).children(text.split("\n").map((line) => div().min_h(16).child(line)))))
        .child(s.tagging ? tagForm(this, s, t, d.hash, () => { s.tagging = false; })
          : h_flex().child(button(t, "ws-tag-commit", "Tag this commit…", () => { s.tagging = true; }))))
      .child(h_flex().flex_none().px(EDGE).py(6).gap(8).items_center().border_t(1).border_color(t.border)
        .child(div().text_size(12).font_semibold().child(plural(d.files.length, "file")))
        .child(div().flex_1())
        .child(div().text_size(11).text_color(t.ansi2).child(`+${added}`))
        .child(div().text_size(11).text_color(t.ansi1).child(`−${deleted}`)))
      .child(fill(v_virtual_list("ws-files", d.files.length, FILE_ROW, (i) => d.files[i].path,
        (range) => d.files.slice(range.start, range.end).map(row))
        .on_item_click((path, cx) => { this.push({ kind: "diff", repo: s.repo, hash: d.hash, path }, cx); cx.notify(); }), "ws-files"));
  }

  renderDiff(s, t) {
    const d = s.data;
    if (!d) return div().flex_1();
    const line = (text) => div().px(EDGE).py(6).child(note(t, text, t.dim));
    if (d.binary) return v_flex().flex_1().child(line("Binary file · no text diff"));
    if (d.lines.length === 0) return v_flex().flex_1().child(line("No text change: mode or type only, or an empty file"));
    return v_flex().flex_1().min_h(0).border_t(1).border_color(t.border)
      .child(diffView("ws-diff", s.model, t))
      .when(Boolean(d.truncated), (el) => el.child(line("Truncated: long lines are cut and only the first 1,500 lines are shown.")));
  }
}
