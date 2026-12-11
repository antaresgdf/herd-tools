// The Markdown preview of an open file: Herdr's Markdown view for the text,
// each line of images (`![alt](src)`) as those images, and, for each
// ```mermaid block, its diagram as an image (lib/diagrams.js),
// with buttons on hover to show it on the whole window (viewer.js) or in the
// browser. The column is a centered page or the pane's width (widthMode).
// Herdr's Markdown view shows no images, so the text between them is its
// own view. Images are read from the document's machine into the app's folder
// (image() shows only those); a web address is a link, not fetched. Diagrams render one at a time on this computer through
// `herdr-tools diagram`, are cached by source and look, and follow the theme.
// render() starts the work it finds (Herdr runs tasks spawned from render);
// it never calls cx.notify() itself.
import { div, image } from "gpui-kit";
import { v_flex, h_flex, TextView } from "gpui-base";
import { notify, shared, setShared, openOverlay } from "herdr";
import { previewParts, imageTarget, appearanceOf, diagramKey, svgSize, fitWidth, columnWidth, MAX_SOURCE, PAGE_WIDTH, RENDERER_PACKAGE as RENDERER } from "./lib/diagrams.js";
import { utf8Length } from "./lib/text.js";
import { imageSize, formatSize } from "./lib/bytes.js";
import { languageOf } from "./lib/lang.js";
import { cachedDiagram, renderDiagram, touchDiagrams, openDiagramInBrowser, dropDiagram, diagramGone, MissingRenderer, readImage, cacheImage, IMAGE_LIMIT } from "./io.js";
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
 * @typedef {{state: "pending"} | {state: "ok", path: string, width: number, height: number}
 *   | {state: "error", error: string} | {state: "web"}} Picture
 */

export class MarkdownPreview {
  /** @param {string} id the views' id prefix @param {string} title the file's name, for the full-screen view
   *  @param {(url: string, cx: any) => void} onLink
   *  @param {{dir: string, machine: string | null}} doc the document's folder (images' paths start there) and machine */
  constructor(id, title, onLink, { dir, machine }) {
    this.id = id;
    this.title = title;
    this.onLink = onLink;
    this.dir = dir;
    this.machine = machine;
    /** @type {Map<string, Picture>} by the image's path or web address */
    this.pictures = new Map();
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
    this.parts = previewParts(text).map((p) => {
      if (p.kind === "diagram") return { ...p, appearance, key: diagramKey(p.source, appearance) };
      if (p.kind === "image") {
        const target = imageTarget(p.src, this.dir);
        return { ...p, target, key: "url" in target ? target.url : target.path };
      }
      return p;
    });
    this.loadPictures(cx);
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

  // loadPictures reads the images the document shows and has not read yet,
  // and forgets the ones it no longer shows.
  loadPictures(cx) {
    const shown = this.parts.filter((p) => p.kind === "image");
    const keys = new Set(shown.map((p) => p.key));
    for (const key of this.pictures.keys()) if (!keys.has(key)) this.pictures.delete(key);
    for (const p of shown) {
      if (this.pictures.has(p.key)) continue;
      if ("url" in p.target) { this.pictures.set(p.key, { state: "web" }); continue; }
      const pending = /** @type {Picture} */ ({ state: "pending" });
      this.pictures.set(p.key, pending);
      const path = p.target.path;
      cx.spawn(async (cx) => {
        const done = await this.readPicture(path);
        if (this.pictures.get(p.key) !== pending) return; // gone or read again meanwhile
        this.pictures.set(p.key, done);
        cx.notify();
      });
    }
  }

  // reloadPictures reads every shown image again: the files may have changed
  // while the preview was closed.
  reloadPictures(cx) {
    for (const [key, d] of this.pictures) if (d.state !== "web") this.pictures.delete(key);
    this.loadPictures(cx);
  }

  /** @param {string} path @returns {Promise<Picture>} */
  async readPicture(path) {
    if (languageOf(path).viewer !== "image") return { state: "error", error: "This file is not an image." };
    try {
      const r = await readImage(path, this.machine);
      if (!r.bytes) return { state: "error", error: `The image is larger than ${formatSize(IMAGE_LIMIT)}.` };
      const ext = path.slice(path.lastIndexOf(".") + 1).toLowerCase();
      const size = ext === "svg" ? svgSize(latin1(r.bytes.subarray(0, 8192))) : imageSize(r.bytes);
      if (!size) return { state: "error", error: ext === "svg" ? "The SVG has no viewBox: its size is unknown." : "The image's size is unknown." };
      return { state: "ok", path: await cacheImage(r.bytes, ext), ...size };
    } catch (e) {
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
        .children(this.parts.map((p, i) => {
          const room = Math.max(MIN_ROOM, inner ?? PAGE_WIDTH - 2 * PAD);
          if (p.kind === "markdown") return TextView.markdown(`${this.id}-${i}`, p.text).selectable(true).on_link_click((url, cx) => this.onLink(url, cx));
          return p.kind === "image" ? this.picture(p, i, t, room) : this.diagram(p, i, t, room);
        })));
  }

  // picture draws an image no wider than room; a click opens it, as its link
  // would. A web address shows as a link to it.
  picture(p, i, t, room) {
    const d = this.pictures.get(p.key) ?? { state: "pending" };
    const open = (_e, cx) => this.onLink(p.src, cx);
    const name = p.alt || p.src;
    if (d.state === "ok") {
      const size = fitWidth(d, room);
      return div().id(`${this.id}-i${i}`).flex_none().w(size.width).h(size.height).cursor_pointer().on_click(open)
        .child(image(d.path).w(size.width).h(size.height));
    }
    if (d.state === "pending") {
      return div().id(`${this.id}-i${i}`).flex_none().h(PENDING_HEIGHT).flex().items_center().justify_center()
        .rounded(6).border_1().border_color(t.border).child(spinner(t, 16));
    }
    if (d.state === "web") {
      return div().id(`${this.id}-i${i}`).text_size(12).text_color(t.muted).cursor_pointer().hover((s) => s.text_color(t.foreground))
        .on_click(open).child(`Image on the web, not loaded: ${name} ↗`);
    }
    return div().id(`${this.id}-i${i}`).text_size(12).text_color(t.ansi1).child(`Image ${p.src}: ${d.error.split("\n")[0]}`);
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

// latin1 reads bytes one char each: enough for an SVG's root tag, whose
// attributes are ASCII.
function latin1(bytes) {
  let out = "";
  for (const b of bytes) out += String.fromCharCode(b);
  return out;
}
