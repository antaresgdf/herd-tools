// Small pieces the views share: program icons, a switch, limit meters and
// status marks. Buttons, tabs and spinners come from ui.js (shared/ui.js).
import { div, image, svg } from "gpui-kit";
import { h_flex, v_flex, Switch } from "gpui-base";
import { GROUP_LABELS, byGroup, percent, resetAt, resetIn, windowLevel } from "./usage.js";

// programIcon draws a program as Herdr's lists do: tinted glyph or picture.
export function programIcon(t, program, size = 14) {
  if (!program?.icon) return div().size(size).flex_none();
  return program.tint
    ? svg(program.icon).size(size).flex_none().text_color(t.foreground)
    : image(program.icon).size(size).flex_none();
}

// toggle is a labelled switch that the keyboard and screen readers know.
export function toggle(t, id, label, on, onChange, { disabled } = /** @type {{ disabled?: boolean }} */ ({})) {
  return Switch.new(id).checked(on).accessibility_label(label).tooltip(label)
    .on_change((value, cx) => { if (!disabled) onChange(value, cx); cx.notify(); })
    .when(Boolean(disabled), (el) => el.opacity(0.45))
    .cursor_pointer().flex_none()
    .child(h_flex().w(30).h(18).px(2).items_center().rounded_full().bg(on ? t.accent : t.input)
      .when(on, (el) => el.justify_end())
      .child(div().size(14).rounded_full().bg(on ? t.accent_foreground : t.background)));
}

// levelColor is a limit level's color: status colors only near the limit.
export const levelColor = (t, lvl) => ({ critical: t.blocked, warning: t.ansi3, normal: t.accent }[lvl] ?? t.accent);

// meter is a thin bar of how much of a window is used, colored by its level.
export function meter(t, w, width = 64, height = 4) {
  const share = Math.max(0, Math.min(100, w.used_percent));
  return div().w(width).h(height).flex_none().rounded_full().bg(t.hover)
    .child(div().h_full().w(`${share}%`).min_w(share > 0 ? height : 0).rounded_full().bg(levelColor(t, windowLevel(w))));
}

// windowLine words one limit window: "5h 62% · resets 17:20, in 1h 40m".
export const windowLine = (w, now) => `${w.name} ${percent(w.used_percent)}${w.resets_at ? ` · resets ${resetAt(w.resets_at, now)}, in ${resetIn(w.resets_at, now)}` : ""}`;

// limitWindows draws every window of a report, grouped: session, weekly, extra.
export function limitWindows(t, report, now, width = 120) {
  const windows = byGroup(report.windows);
  const grouped = new Set(windows.map((w) => w.group)).size > 1;
  const rows = [];
  windows.forEach((w, i) => {
    if (grouped && w.group !== windows[i - 1]?.group) {
      rows.push(div().pt(i ? 4 : 0).text_size(11).text_color(t.dim).child(GROUP_LABELS[w.group] ?? w.group));
    }
    rows.push(h_flex().gap(8).items_center().text_size(12)
      .child(div().w(80).flex_none().truncate().text_color(t.muted).child(w.name))
      .child(meter(t, w, width, 6))
      .child(div().w(36).flex_none().text_right().text_color(t.foreground).child(percent(w.used_percent)))
      .child(div().text_color(t.dim).child(w.resets_at ? `resets ${resetAt(w.resets_at, now)} · in ${resetIn(w.resets_at, now)}` : "")));
  });
  return v_flex().gap(6).children(rows);
}

// badge is a small labelled pill.
export function badge(t, text, color) {
  return div().h(18).px(6).flex_none().flex().items_center().rounded(5).text_size(10.5).font_medium()
    .bg(/** @type {import("gpui-kit").Color} */ (`${color}26`)).text_color(color).child(text);
}

// statusColor is an agent status's theme color.
export const statusColor = (t, status) => t[status] ?? t.dim;

// section is a titled group of a page.
export function section(t, title, ...right) {
  return h_flex().h(28).flex_none().items_center().justify_between()
    .child(div().text_size(11.5).font_medium().text_color(t.dim).child(title))
    .child(h_flex().gap(6).items_center().children(right));
}
