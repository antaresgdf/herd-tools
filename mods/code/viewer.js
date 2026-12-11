// A diagram on the whole window: an overlay the Markdown preview opens
// (preview.js). It fits the diagram first; the wheel and the trackpad move it,
// ⌘ with the wheel and a pinch zoom it around the pointer, a drag moves it, a
// double click switches between fit and 100%; it zooms up to MAX_ZOOM. Escape
// closes. Herdr draws nothing for one huge image, so the view draws PNGs: a
// backdrop of the whole diagram that every gesture moves and scales, and,
// SETTLE_MS after a gesture stops, a sharp PNG of the part on screen at the
// zoom on top of it (lib/diagrams.js: sharpRegion).
import { div, image } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, theme, settings, closeOverlay, notify } from "herdr";
import { zoomLimits, zoomBy, clampPan, zoomAround, sharpRegion, RENDERER_PACKAGE } from "./lib/diagrams.js";
import { openDiagramInBrowser, viewerBackdrop, viewerRegion, dropRegion, dropStaleRegions, MissingRenderer } from "./io.js";
import { toolButton } from "./widgets.js";
import { spinner } from "./ui.js";

// How much a wheel step with ⌘ zooms: the scale changes by exp(-delta / WHEEL_ZOOM).
const WHEEL_ZOOM = 300;
// How long the view waits after the last change before it draws the part on screen sharp.
const SETTLE_MS = 160;

export class DiagramViewer {
  constructor(cx) {
    /** @type {{overlay: string, title: string, source: string, appearance: "light" | "dark", key: string}} */
    this.p = /** @type {any} */ (props());
    this.view = null; // the diagram's viewBox, once the backdrop is drawn
    this.size = null; // its width and height
    this.backdrop = null; // the backdrop PNG's path
    this.error = null;
    this.sharp = null; // {path, region}: the part on screen, drawn at the zoom
    this.sharpening = false; // a sharp PNG is being drawn
    this.again = false; // the view changed while it was
    this.settle = 0; // the last change, for SETTLE_MS
    this.regions = 0; // sharp PNGs drawn, for their names
    this.started = Date.now(); // for their names too: Herdr keeps an image by its path
    this.handle = cx.focus_handle();
    this.handle.focus(); // here, in init: Herdr refuses focus() during render
    this.box = null; // the viewport, in view pixels
    this.scale = null; // null: not placed yet, then fit
    this.pan = { x: 0, y: 0 };
    this.drag = null; // {from: Point, pan} while the mouse moves it
    this.pointer = null; // the pointer in the viewport, for zooming around it
    this.opening = false;
    this.closed = false;
    cx.spawn(async (cx) => {
      try {
        await dropStaleRegions(this.p.key); // views that ended without close(), as when Herdr quit
        const { path, view } = await viewerBackdrop(this.p.source, this.p.appearance, this.p.key);
        this.backdrop = path;
        this.view = view;
        this.size = { width: view.width, height: view.height };
        if (this.box) this.fit();
      } catch (e) {
        this.error = e instanceof MissingRenderer ? `Install ${RENDERER_PACKAGE} first.` : String(e?.message ?? e);
      }
      cx.notify();
    });
  }

  // changed starts the wait for the view to settle, then draws it sharp.
  changed(cx) {
    const at = ++this.settle;
    cx.timer.after(SETTLE_MS, (cx) => { if (at === this.settle) this.sharpen(cx); });
  }

  // sharpen draws the part on screen at the zoom, one PNG at a time; the
  // backdrop shows meanwhile, and alone where it is sharp enough.
  sharpen(cx) {
    if (!this.view || !this.box || this.scale === null) return;
    if (this.sharpening) { this.again = true; return; }
    const want = sharpRegion(this.pan, this.scale, this.box, this.view);
    if (!want) {
      if (this.sharp) { dropRegion(this.sharp.path); this.sharp = null; cx.notify(); }
      return;
    }
    this.sharpening = true;
    const n = ++this.regions;
    cx.spawn(async (cx) => {
      try {
        const path = await viewerRegion(this.p.source, this.p.appearance, this.p.key, this.started, n, want.region, want.px);
        const old = this.sharp;
        this.sharp = { path, region: want.region };
        if (old) await dropRegion(old.path);
        if (this.closed) { await dropRegion(path); return; }
      } catch (e) {
        console.error(`code: diagram view: ${e?.message ?? e}`); // the backdrop stays
      }
      this.sharpening = false;
      cx.notify();
      if (this.again) { this.again = false; this.sharpen(cx); }
    });
  }

  limits() {
    return zoomLimits(this.size, this.box);
  }

  drawn(scale = this.scale) {
    return { width: this.size.width * scale, height: this.size.height * scale };
  }

  // place sets the scale and keeps the diagram's point under `at` (default: the
  // viewport's center) where it was.
  place(next, at) {
    const point = at ?? { x: this.box.width / 2, y: this.box.height / 2 };
    const pan = this.scale === null ? this.pan : zoomAround(this.pan, this.scale, next, point);
    this.scale = next;
    this.pan = clampPan(pan, this.drawn(), this.box);
  }

  fit() {
    this.scale = null;
    this.place(this.limits().fit);
  }

  zoom(direction, at) {
    this.place(zoomBy(this.scale, direction, this.limits().max), at);
  }

  actual(at) {
    this.place(1, at);
  }

  measure({ width, height }, cx) {
    const z = /** @type {number} */ (settings().zoom);
    const box = { width: width / z, height: height / z };
    if (this.box && box.width === this.box.width && box.height === this.box.height) return;
    this.box = box;
    if (!this.size) return;
    if (this.scale === null) this.fit();
    else this.pan = clampPan(this.pan, this.drawn(), this.box);
    this.changed(cx);
    cx.notify();
  }

  // local turns an event's position (window pixels) into view pixels.
  local(position) {
    const z = /** @type {number} */ (settings().zoom);
    return { x: position.x / z, y: position.y / z };
  }

  openInBrowser(cx) {
    if (this.opening) return;
    this.opening = true;
    cx.spawn(async (cx) => {
      try {
        await openDiagramInBrowser(this.p.source, this.p.appearance, this.p.key);
      } catch (e) {
        const body = e instanceof MissingRenderer ? `Install ${RENDERER_PACKAGE} first.` : String(e?.message ?? e);
        notify({ title: "Cannot open the diagram", body, level: "error" });
      }
      this.opening = false;
      cx.notify();
    });
  }

  // dismiss closes the view: Esc or its close button. Herdr then calls close().
  dismiss() {
    closeOverlay(this.p.overlay);
  }

  // close is Herdr's last call when the overlay goes, however it goes: the
  // sharp PNG goes too, and one still being drawn when it arrives.
  close() {
    this.closed = true;
    if (this.sharp) dropRegion(this.sharp.path);
  }

  render(cx) {
    const t = /** @type {Record<string, any>} */ (theme());
    const placed = Boolean(this.box && this.size && this.scale !== null);
    const limits = placed ? this.limits() : null;
    const percent = placed ? `${Math.round(this.scale * 100)}%` : "";
    const bar = h_flex().h(40).flex_none().px(10).gap(4).items_center().bg(t.chrome).border_b(1).border_color(t.border)
      .text_size(12).text_color(t.muted)
      .child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(this.p.title))
      .child(div().id("dv-percent").w(48).flex_none().child(percent))
      .child(toolButton(t, "dv-out", "zoom-out", "Zoom Out (⌘-)", (_e, cx) => { this.zoom(-1); this.changed(cx); cx.notify(); }, { size: 26, disabled: !placed || this.scale <= 0.1 }))
      .child(toolButton(t, "dv-in", "zoom-in", "Zoom In (⌘=)", (_e, cx) => { this.zoom(1); this.changed(cx); cx.notify(); }, { size: 26, disabled: !placed || this.scale >= limits.max }))
      .child(toolButton(t, "dv-fit", "fit", "Fit (⌘0)", (_e, cx) => { this.fit(); this.changed(cx); cx.notify(); }, { size: 26, disabled: !placed }))
      .child(h_flex().id("dv-actual").h(26).px(6).flex_none().items_center().rounded(5).cursor_pointer().role("button")
        .accessibility_label("Actual Size").tooltip("Actual Size (⌘1)")
        .hover((s) => s.bg(t.hover).text_color(t.foreground))
        .on_click((_e, cx) => { if (placed) { this.actual(); this.changed(cx); cx.notify(); } })
        .child("1:1"))
      .child(toolButton(t, "dv-browser", "external", "Open in Browser: text you can select and find", (_e, cx) => this.openInBrowser(cx), { size: 26, disabled: this.opening }))
      .child(toolButton(t, "dv-close", "x", "Close (Esc)", () => this.dismiss(), { size: 26 }));
    const body = div().id("dv-body").flex_1().min_h(0).relative().overflow_hidden()
      .when(Boolean(this.drag), (el) => el.cursor_grabbing()).when(!this.drag, (el) => el.cursor_grab())
      .on_size_change((size, cx) => this.measure(size, cx))
      .on_mouse_move((e) => { this.pointer = this.local(e.local_position); })
      .on_mouse_down("left", (e, cx) => {
        if (!placed) return;
        const at = this.local(e.local_position ?? e.position);
        if (e.click_count === 2) {
          if (this.scale < 1) this.actual(at); else this.fit();
          this.changed(cx);
        } else this.drag = { from: this.local(e.position), pan: this.pan };
        cx.notify();
      })
      .on_window_mouse_move((e, cx) => {
        if (!this.drag) return;
        if (e.pressed_button !== "left") { this.drag = null; cx.notify(); return; }
        const at = this.local(e.position);
        const pan = { x: this.drag.pan.x + at.x - this.drag.from.x, y: this.drag.pan.y + at.y - this.drag.from.y };
        this.pan = clampPan(pan, this.drawn(), this.box);
        this.changed(cx);
        cx.notify();
      })
      .on_window_mouse_up("left", (_e, cx) => { if (this.drag) { this.drag = null; cx.notify(); } })
      .on_scroll_wheel((e, cx) => {
        if (!placed) return;
        const at = e.local_position ? this.local(e.local_position) : this.pointer ?? undefined;
        if (e.modifiers.platform || e.modifiers.control) {
          // The wheel up (away) zooms in, as in browsers and maps; GPUI gives it a positive delta.
          const next = Math.min(limits.max, Math.max(0.1, this.scale * Math.exp(e.delta.y / WHEEL_ZOOM)));
          this.place(next, at);
        } else {
          const z = /** @type {number} */ (settings().zoom);
          this.pan = clampPan({ x: this.pan.x + e.delta.x / z, y: this.pan.y + e.delta.y / z }, this.drawn(), this.box);
        }
        this.changed(cx);
        cx.notify();
      })
      .on_pinch((e, cx) => {
        if (!placed) return;
        const at = e.local_position ? this.local(e.local_position) : this.pointer ?? undefined;
        this.place(Math.min(limits.max, Math.max(0.1, this.scale * (1 + e.delta))), at);
        this.changed(cx);
        cx.notify();
      })
      .when(!placed, (el) => el.flex().items_center().justify_center().text_color(t.muted)
        .child(this.error ? div().text_color(t.ansi1).child(`Cannot draw the diagram: ${this.error.split("\n")[0]}`) : spinner(t, 18)))
      .when(placed, (el) => {
        const size = this.drawn();
        const at = (x, y) => ({ x: this.pan.x + (x - this.view.x) * this.scale, y: this.pan.y + (y - this.view.y) * this.scale });
        el = el.child(image(this.backdrop).absolute().left(this.pan.x).top(this.pan.y).w(size.width).h(size.height));
        if (!this.sharp) return el;
        // The sharp PNG is transparent: the backdrop under it must not show through.
        const r = this.sharp.region, p = at(r.x, r.y), w = r.width * this.scale, h = r.height * this.scale;
        return el.child(div().absolute().left(p.x).top(p.y).w(w).h(h).bg(t.background))
          .child(image(this.sharp.path).absolute().left(p.x).top(p.y).w(w).h(h));
      });
    return v_flex().id("diagram-viewer").size_full().bg(t.background).text_color(t.foreground)
      .track_focus(this.handle)
      .on_key_down((e, cx) => {
        const k = e.keystroke;
        if (k === "escape") return this.dismiss();
        if (!placed) return;
        if (k === "cmd-=" || k === "cmd-+" || k === "cmd-shift-=") this.zoom(1, this.pointer ?? undefined);
        else if (k === "cmd--") this.zoom(-1, this.pointer ?? undefined);
        else if (k === "cmd-0") this.fit();
        else if (k === "cmd-1") this.actual(this.pointer ?? undefined);
        else return;
        this.changed(cx);
        cx.stop_propagation();
        cx.notify();
      })
      .child(bar)
      .child(body);
  }
}
