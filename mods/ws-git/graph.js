// One commit's cell of the commit graph, painted with native paths from the
// row ws log -graph lays out: lines between lane columns and the dot.
import { div, PathBuilder } from "gpui-kit";
import { laneColors } from "./ui.js";

const LANE = 12; // px between lanes
const MAX_LANES = 10; // wider graphs are cut at the right edge

export const graphWidth = (rows) => Math.min(MAX_LANES, Math.max(1, ...rows.map((r) => r?.width ?? 1))) * LANE + 4;

// graphCell paints row in a box of width × height. A segment [x1, y1, x2, y2]
// runs between lanes, with y 0 at the top, 1 at the dot and 2 at the bottom.
// A line has the color of the lane it belongs to: the upper lane above the
// dot, the lower one below it.
export function graphCell(row, merge, width, height, t) {
  const colors = laneColors(t);
  const x = (lane) => 6 + lane * LANE;
  const y = (level) => (level * height) / 2;
  const byColor = new Map();
  for (const [x1, y1, x2, y2] of row.lines) {
    const lane = y1 === 0 ? x1 : x2;
    // Keep each builder call's result: the builder may be immutable.
    let path = (byColor.get(lane) ?? PathBuilder.stroke(1.5)).move_to(x(x1), y(y1));
    if (x1 === x2) {
      path = path.line_to(x(x2), y(y2));
    } else {
      const mid = (y(y1) + y(y2)) / 2;
      path = path.cubic_bezier_to(x(x2), y(y2), x(x1), mid, x(x2), mid);
    }
    byColor.set(lane, path);
  }
  const color = colors[row.lane % colors.length];
  const lines = [...byColor].map(([lane, path]) =>
    globalThis.window.paint_path(path.build(), colors[lane % colors.length]).absolute().top(0).left(0).size_full());
  const dot = div().absolute().left(x(row.lane) - 4).top(y(1) - 4).size(8).rounded(4)
    .when(merge, (el) => el.border_2().border_color(color).bg(t.surface))
    .when(!merge, (el) => el.bg(color));
  return div().w(width).h(height).flex_none().relative().overflow_hidden().children([...lines, dot]);
}
