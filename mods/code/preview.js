// The Markdown preview of an open file: Herdr's Markdown view for the text
// and, for each ```mermaid block, its diagram as an image (lib/diagrams.js),
// with buttons on hover to show it on the whole window (viewer.js) or in the
// browser. The column is a centered page or the pane's width (widthMode).
// Herdr's Markdown view shows no images, so the text between diagrams is its
// own view. Diagrams render one at a time on this computer through
// `herdr-tools diagram`, are cached by source and look, and follow the theme.
// render() starts the work it finds (Herdr runs tasks spawned from render);
// it never calls cx.notify() itself.
import { div, image } from "gpui-kit";
import { v_flex, h_flex, TextView } from "gpui-base";
import { notify, shared, setShared, openOverlay } from "herdr";
import { previewParts, appearanceOf, diagramKey, svgSize, fitWidth, columnWidth, MAX_SOURCE, PAGE_WIDTH, RENDERER_PACKAGE as RENDERER } from "./lib/diagrams.js";
import { utf8Length } from "./lib/text.js";
import { cachedDiagram, renderDiagram, touchDiagrams, openDiagramInBrowser, dropDiagram, diagramGone, MissingRenderer } from "./io.js";
import { installPackage } from "./lsp.js";
import { spinner } from "./ui.js";
import { toolButton } from "./widgets.js";
import { MODS } from "./contracts.js";

// The space on each side of the preview's column, and the least width a
// diagram gets in a narrow pane (it overflows rather than vanish).
const PAD = 28, MIN_ROOM = 120;
// The space a diagram takes while it renders, before its size is known.
const PENDING_HEIGHT = 120;
// When the renderer was last installed (ms): every copy's preview renders the
// diagrams that waited for it, not only the one whose button was clicked.
const INSTALLED = "code.diagramRenderer";

/**
 * @typedef {{state: "pending"} | {state: "ok", path: string, width: number, height: number}
 *   | {state: "error", error: string, final?: boolean} | {state: "missing"}} Diagram
 */

export class MarkdownPreview {
  /** @param {string} id the views' id prefix @param {string} title the file's name, for the full-screen view
   *  @param {(url: string, cx: any) => void} onLink */
  constructor(id, title, onLink) {
    this.id = id;
    this.title = title;
    this.onLink = onLink;
    this.hovered = null; // the key of the diagram under the pointer, which shows its buttons
    this.text = null;
    this.appearance = null;
    this.parts = [];
    /** @type {Map<string, Diagram>} by diagramKey */
    this.diagrams = new Map();
    this.queue = []; // diagram parts waiting for the renderer
    this.running = false;
    this.installing = false;
    this.installed = shared(INSTALLED) ?? null;
  }

  // update splits the document again when its text or the theme's look
  // changed, and queues the diagrams not yet rendered.
  update(text, background, cx) {
    const appearance = appearanceOf(background);
    const installed = shared(INSTALLED) ?? null;
    if (installed !== this.installed) {
      this.installed = installed;
      this.retry((d) => d.state === "missing", cx);
    }
    if (text === this.text && appearance === this.appearance) return;
    this.text = text;
    this.appearance = appearance;
    this.parts = previewParts(text).map((p) => (p.kind === "diagram" ? { ...p, appearance, key: diagramKey(p.source, appearance) } : p));
    const diagrams = this.parts.filter((p) => p.kind === "diagram");
    const keys = new Set(diagrams.map((p) => p.key));
    for (const key of this.diagrams.keys()) if (!keys.has(key)) this.diagrams.delete(key);
    this.queue = this.queue.filter((p) => keys.has(p.key));
    for (const p of diagrams) {
      if (this.diagrams.has(p.key)) continue;
      if (utf8Length(p.source) > MAX_SOURCE) {
        this.diagrams.set(p.key, { state: "error", final: true, error: `The diagram is larger than ${MAX_SOURCE / 1000} KB and is not rendered.` });
        continue;
      }
      this.diagrams.set(p.key, { state: "pending" });
      this.queue.push(p);
    }
    if (keys.size) {
      cx.spawn(async (cx) => {
        try {
          await touchDiagrams([...keys]);
          // Another copy may have pruned a file this one shows: draw it again.
          for (const key of keys) {
            if (this.diagrams.get(key)?.state === "ok" && (await diagramGone(key))) this.retry((d) => d === this.diagrams.get(key), cx);
          }
        } catch (e) {
          console.error(`code: diagram cache: ${e?.message ?? e}`);
        }
      });
    }
    this.pump(cx);
  }

  // pump renders the queued diagrams one at a time, from the cache when it has them.
  pump(cx) {
    if (this.running || !this.queue.length) return;
    this.running = true;
    cx.spawn(async (cx) => {
      while (this.queue.length) {
        const p = this.queue.shift();
        if (this.diagrams.get(p.key)?.state !== "pending") continue;
        const done = await this.render1(p);
        // The text or the look may have changed meanwhile: a diagram no longer shown stays out.
        if (this.diagrams.get(p.key)?.state !== "pending") continue;
        this.diagrams.set(p.key, done);
        cx.notify();
      }
      this.running = false;
    });
  }

  /** @returns {Promise<Diagram>} */
  async render1({ source, appearance, key }) {
    try {
      const cached = await cachedDiagram(key);
      if (cached) {
        const size = svgSize(cached.svg);
        if (size) return { state: "ok", path: cached.path, ...size };
        await dropDiagram(key); // a cache file without a size: render it anew
      }
      const { path, svg } = await renderDiagram(source, appearance, key);
      const size = svgSize(svg);
      if (!size) {
        await dropDiagram(key);
        return { state: "error", error: "The renderer gave an SVG without a size." };
      }
      return { state: "ok", path, ...size };
    } catch (e) {
      if (e instanceof MissingRenderer) return { state: "missing" };
      return { state: "error", error: String(e?.message ?? e) };
    }
  }

  // retry renders again the shown diagrams whose state matches: after an
  // install, or when the person opens the preview again (an error may have
  // passed: a timeout, a renderer being installed).
  retry(matches, cx) {
    for (const p of this.parts) {
      const d = p.kind === "diagram" ? this.diagrams.get(p.key) : null;
      if (d && d.state !== "pending" && matches(d)) {
        this.diagrams.set(p.key, { state: "pending" });
        this.queue.push(p);
      }
    }
    this.pump(cx);
  }

  // install installs the renderer and tells every copy (INSTALLED), which
  // then renders the diagrams that waited for it.
  install(cx) {
    if (this.installing) return;
    this.installing = true;
    cx.spawn(async (cx) => {
      try {
        await installPackage(RENDERER);
        notify({ title: "Diagrams", body: "The diagram renderer is installed.", level: "info" });
        setShared(INSTALLED, Date.now());
      } catch (e) {
        notify({ title: "Could not install the diagram renderer", body: String(e?.message ?? e), level: "error" });
      }
      this.installing = false;
      cx.notify();
    });
  }

  /**
   * The preview: a column as wide as the width mode (widthMode) says, centered
   * in the pane. paneWidth is the space the preview has (null: not measured yet).
   * @param {Record<string, any>} t theme colors @param {number | null} paneWidth
   */
  render(t, paneWidth) {
    const column = columnWidth(widthMode(), paneWidth);
    const inner = column === null ? null : column - 2 * PAD;
    return h_flex().w_full().justify_center()
      .child(v_flex().px(PAD).py(20).gap(12).when(column !== null, (el) => el.w(column)).when(column === null, (el) => el.w_full())
        .children(this.parts.map((p, i) => (p.kind === "markdown"
          ? TextView.markdown(`${this.id}-${i}`, p.text).selectable(true).on_link_click((url, cx) => this.onLink(url, cx))
          : this.diagram(p, i, t, Math.max(MIN_ROOM, inner ?? PAGE_WIDTH - 2 * PAD))))));
  }

  diagram(p, i, t, room) {
    const d = this.diagrams.get(p.key) ?? { state: "pending" };
    const box = div().id(`${this.id}-d${i}`).flex_none();
    if (d.state === "ok") {
      const size = fitWidth(d, room);
      const hovered = this.hovered === p.key;
      return box.relative().w(size.width).h(size.height)
        .on_hover((on, cx) => { if (on) this.hovered = p.key; else if (this.hovered === p.key) this.hovered = null; cx.notify(); })
        .on_mouse_down("left", (e, cx) => { if (e.click_count === 2) { this.openFull(p, i); cx.stop_propagation(); } })
        .child(image(d.path).w(size.width).h(size.height))
        .when(hovered, (el) => el.child(h_flex().absolute().top(6).right(6).gap(2).p(2).rounded(6).bg(t.chrome).border_1().border_color(t.border)
          .child(toolButton(t, `${this.id}-full${i}`, "maximize", "Full Screen (double-click)", () => this.openFull(p, i), { size: 24 }))
          .child(toolButton(t, `${this.id}-web${i}`, "external", "Open in Browser", (_e, cx) => this.openInBrowser(p, cx), { size: 24 }))));
    }
    if (d.state === "pending") {
      return box.h(PENDING_HEIGHT).flex().items_center().justify_center().rounded(6).border_1().border_color(t.border)
        .child(spinner(t, 16));
    }
    const code = TextView.markdown(`${this.id}-c${i}`, `\`\`\`mermaid\n${p.source}\n\`\`\``).selectable(true);
    if (d.state === "error") {
      // The error first: a long diagram's code would push it out of sight.
      return v_flex().gap(4)
        .child(div().text_size(12).text_color(t.ansi1).child(`Diagram error: ${d.error.split("\n")[0]}`))
        .child(code);
    }
    return v_flex().gap(6)
      .child(h_flex().gap(8).items_center().text_size(12).text_color(t.muted)
        .child("Diagrams need the diagram renderer.")
        .child(h_flex().id(`${this.id}-install${i}`).h(22).px(8).items_center().rounded(4).bg(t.raised)
          .text_color(t.foreground).role("button")
          .when(!this.installing, (el) => el.cursor_pointer().hover((s) => s.bg(t.hover)).on_click((_e, cx) => { this.install(cx); cx.notify(); }))
          .child(this.installing ? "Installing…" : `Install ${RENDERER}`)))
      .child(code);
  }

  // openFull shows a diagram on the whole window (viewer.js).
  openFull(p, i) {
    this.hovered = null; // the overlay takes the pointer: no hover end comes
    const count = this.parts.filter((q) => q.kind === "diagram").length;
    const n = this.parts.slice(0, i + 1).filter((q) => q.kind === "diagram").length;
    openOverlay({ mod: MODS.code, kind: "dialog", width: 1, height: 1, modal: true, props: {
      view: "diagram", source: p.source, appearance: p.appearance, key: p.key,
      title: count > 1 ? `${this.title} — diagram ${n} of ${count}` : `${this.title} — diagram`,
    } });
  }

  openInBrowser(p, cx) {
    cx.spawn(async () => {
      try {
        await openDiagramInBrowser(p.source, p.appearance, p.key);
      } catch (e) {
        const body = e instanceof MissingRenderer ? `Install ${RENDERER} first.` : String(e?.message ?? e);
        notify({ title: "Cannot open the diagram", body, level: "error" });
      }
    });
  }
}

// The preview's width mode for every copy, kept across restarts (shared state):
// "page", a centered column, or "full", the pane's width.
const WIDTH = "code.markdownWidth";

/** @returns {"page" | "full"} */
export function widthMode() {
  return shared(WIDTH) === "full" ? "full" : "page";
}

export function toggleWidth() {
  setShared(WIDTH, widthMode() === "page" ? "full" : "page");
}
