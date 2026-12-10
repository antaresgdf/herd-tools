// Small pieces of the editor's UI on top of ui.js (shared with the Repos panel).
import { div, svg } from "gpui-kit";
import { h_flex } from "gpui-base";

export const ICONS = "mods/code/icons";

export function icon(name, size = 14) {
  return svg(`${ICONS}/${name}.svg`).size(size).flex_none();
}

// toolButton is a small square icon button for headers and bars.
export function toolButton(t, id, name, label, onClick, { active = false, disabled = false, size = 24 } = {}) {
  return h_flex().id(id).size(size).flex_none().items_center().justify_center().rounded(5)
    .accessibility_label(label).tooltip(label).role("button").disabled(disabled)
    .text_color(active ? t.foreground : t.muted).when(active, (el) => el.bg(t.selected))
    .when(disabled, (el) => el.opacity(0.4))
    .when(!disabled, (el) => el.cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground))
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((e, cx) => { cx.stop_propagation(); onClick(e, cx); cx.notify(); }))
    .child(icon(name, 14));
}

// textToggle is a two-letter toggle such as "Aa" for the find options.
export function textToggle(t, id, text, label, on, onClick) {
  return h_flex().id(id).h(20).px(4).flex_none().items_center().justify_center().rounded(4).text_size(11)
    .font_family("JetBrains Mono").accessibility_label(label).tooltip(label).role("button").cursor_pointer()
    .text_color(on ? t.accent_foreground : t.muted).when(on, (el) => el.bg(t.accent))
    .when(!on, (el) => el.hover((s) => s.bg(t.hover)))
    .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
    .on_click((e, cx) => { onClick(e, cx); cx.notify(); })
    .child(text);
}

export function statusColor(code, t) {
  return code === "A" ? t.ansi2 : code === "D" || code === "U" ? t.ansi1 : code === "R" ? t.ansi4 : t.blocked;
}

export function severityColor(severity, t) {
  return severity === 1 ? t.ansi1 : severity === 2 ? t.blocked : t.ansi4;
}

// highlighted draws text with the characters at positions in the accent color.
export function highlighted(text, positions, t, color) {
  if (!positions?.length) return div().child(text);
  const set = new Set(positions);
  const parts = [];
  let run = "", on = false;
  for (let i = 0; i < text.length; i++) {
    const hit = set.has(i);
    if (hit !== on && run) { parts.push([run, on]); run = ""; }
    on = hit;
    run += text[i];
  }
  if (run) parts.push([run, on]);
  return h_flex().min_w(0).children(parts.map(([s, hit]) => div().flex_none().when(hit, (el) => el.text_color(t.accent).font_semibold())
    .when(!hit && Boolean(color), (el) => el.text_color(color)).child(s)));
}

// rangeText draws a line with ranges [start, end) marked, as search results do.
export function rangeText(text, ranges, t) {
  const parts = [];
  let at = 0;
  for (const r of ranges) {
    if (r.start > at) parts.push([text.slice(at, r.start), false]);
    parts.push([text.slice(r.start, r.end), true]);
    at = r.end;
  }
  if (at < text.length) parts.push([text.slice(at), false]);
  return h_flex().min_w(0).overflow_hidden().children(parts.map(([s, hit], i) => div().id(`r${i}`).flex_none()
    .when(hit, (el) => el.bg(t.selection).rounded(2).text_color(t.foreground)).child(s.replace(/\t/g, "  "))));
}
