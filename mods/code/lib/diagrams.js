// Mermaid diagrams and images in the Markdown preview, as data: where they
// are in a document, the parts the preview draws, the cache's names and sizes.
// Herdr's Markdown view shows no images, so the preview draws the Markdown
// between them as its own parts and each diagram or image between them.
// The view (preview.js) renders and shows them.

import { resolve } from "./paths.js";

// The bound on one diagram's source, in bytes: herdr-tools' MaxDiagramSource
// (ws/internal/install/diagram.go). The source is a command argument.
export const MAX_SOURCE = 100_000;

// A diagram unused this long leaves the cache.
export const CACHE_DAYS = 30;

// The renderer and its arguments, in every cache key: a release with another
// merman or other flags draws diagrams anew. The merman version is the one
// tools/deps.json pins (tools/dist.test.mjs checks); raise the number with the
// arguments of ws/internal/install/diagram.go.
export const RENDERER = "merman-0.12.3+1";

// herdr-tools' package with the renderer (DiagramPackage in ws/internal/install).
export const RENDERER_PACKAGE = "merman";

/**
 * diagramFiles are a diagram's files in the cache: the SVG the preview shows,
 * the page the browser opens, and the full-screen view's backdrop PNG with its
 * viewBox (JSON).
 * @param {string} key
 */
export function diagramFiles(key) {
  return { svg: `${key}.svg`, page: `${key}.html`, backdrop: `${key}.view.png`, view: `${key}.view.json` };
}

/**
 * regionFile names a sharp region PNG of a full-screen view of key. Herdr
 * keeps an image by its path, so every PNG gets a name of its own: the view's
 * start (ms) and the PNG's number in it.
 * @param {string} key @param {number} view @param {number} n
 */
export function regionFile(key, view, n) {
  return `${key}.region-${view.toString(36)}-${n}.png`;
}

/**
 * staleRegions are the sharp region PNGs of key that a full-screen view
 * started more than age ms before now left behind (Herdr closed it): views
 * still open, here or in another copy, keep theirs.
 * @param {string[]} files @param {string} key @param {number} now @param {number} age
 */
export function staleRegions(files, key, now, age) {
  const prefix = `${key}.region-`;
  return files.filter((f) => {
    if (!f.startsWith(prefix)) return false;
    const started = parseInt(f.slice(prefix.length).split("-")[0], 36);
    return !(now - started < age);
  });
}

/** cacheFile says a file in the diagram folder is a cached one (pruneIndex): not the index itself. */
export function cacheFile(name) {
  return name !== "index.json" && /\.(svg|html|png|json)$/.test(name);
}

const FENCE_OPEN = /^( {0,3})(`{3,}|~{3,})(.*)$/;
const FENCE_CLOSE = /^ {0,3}(`{3,}|~{3,})[ \t]*$/;
// A link reference definition on one line: `[label]: url`. Footnotes
// (`[^1]: …`) are left alone: each part would show them again.
const DEFINITION = /^ {0,3}\[(?!\^)[^\]]+\]:[ \t]*\S/;
// An inline image: `![alt](src)`, `![alt](<src with spaces>)`, with an
// optional title. A line of nothing but images is a block of images.
const IMAGE_SRC = String.raw`!\[([^\]]*)\]\(\s*(<[^>\n]*>|[^\s)]+)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`;
const IMAGE_LINE = new RegExp(String.raw`^ {0,3}(?:${IMAGE_SRC}[ \t]*)+$`);
const IMAGE_ONE = new RegExp(IMAGE_SRC, "g");

/**
 * splitParts cuts Markdown at its fenced ```mermaid (or ~~~mermaid) blocks and
 * at its lines of nothing but images (`![alt](src)`).
 * Only fences that start a line (up to three spaces in) count, as CommonMark
 * says; a fence in a blockquote stays code. A block that never closes stays
 * Markdown: it is a diagram being typed. Fences inside other code blocks are
 * code, and so are images there. An image inside text, a quote, a list or a
 * link stays Markdown. Parts are {kind: "markdown", text},
 * {kind: "diagram", source} and {kind: "image", src, alt}: src as written.
 * Link reference definitions outside code are listed too: each Markdown part
 * needs them for its links, as the document has one set.
 * @param {string} markdown
 * @returns {{parts: ({kind: "markdown", text: string, openAt?: number} | {kind: "diagram", source: string} | {kind: "image", src: string, alt: string})[], definitions: string[]}}
 */
export function splitParts(markdown) {
  const lines = markdown.split(/\r?\n/);
  const parts = [], definitions = [];
  let from = 0; // first line of the Markdown not yet in a part
  let fence = null; // {char, length, indent, start, diagram}
  const markdownUpTo = (end, open = null) => {
    const text = lines.slice(from, end).join("\n");
    if (!text.trim()) return;
    // openAt: the line in this part where a fence opens and never closes; what
    // previewParts adds goes before it, not into the code.
    parts.push(open === null ? { kind: "markdown", text } : { kind: "markdown", text, openAt: open - from });
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (fence) {
      const close = FENCE_CLOSE.exec(line);
      if (close && close[1][0] === fence.char && close[1].length >= fence.length) {
        if (fence.diagram) {
          markdownUpTo(fence.start);
          const body = lines.slice(fence.start + 1, i).map((l) => stripIndent(l, fence.indent));
          parts.push({ kind: "diagram", source: body.join("\n") });
          from = i + 1;
        }
        fence = null;
      }
      continue;
    }
    const open = FENCE_OPEN.exec(line);
    if (open && !(open[2][0] === "`" && open[3].includes("`"))) {
      const language = open[3].trim().split(/\s+/)[0].toLowerCase();
      fence = { char: open[2][0], length: open[2].length, indent: open[1].length, start: i, diagram: language === "mermaid" };
      continue;
    }
    if (IMAGE_LINE.test(line)) {
      markdownUpTo(i);
      for (const m of line.matchAll(IMAGE_ONE)) {
        const src = m[2].startsWith("<") ? m[2].slice(1, -1) : m[2];
        parts.push({ kind: "image", src, alt: m[1] });
      }
      from = i + 1;
      continue;
    }
    if (DEFINITION.test(line)) definitions.push(line.trim());
  }
  markdownUpTo(lines.length, fence ? fence.start : null);
  return { parts, definitions };
}

/**
 * imageTarget is where an image's src points, from the folder of the document
 * that names it: {url} for a web address (the preview does not fetch it), or
 * {path}, absolute. A file: URL and percent escapes count as a path.
 * @param {string} src @param {string} dir
 * @returns {{url: string} | {path: string}}
 */
export function imageTarget(src, dir) {
  if (/^[a-z][a-z0-9+.-]*:/i.test(src) && !/^file:/i.test(src)) return { url: src };
  const raw = src.replace(/^file:\/\//i, "").split(/[?#]/)[0];
  let path = raw;
  try { path = decodeURIComponent(raw); } catch { /* a stray % is part of the name */ }
  return { path: resolve(dir, path) };
}

// stripIndent removes up to n spaces a fence's own indent put before its lines.
function stripIndent(line, n) {
  let i = 0;
  while (i < n && line[i] === " ") i++;
  return line.slice(i);
}

/**
 * previewParts are the parts the preview draws: with diagrams or images, each
 * Markdown part ends with the document's link reference definitions, so a
 * link in one part finds a definition written in another.
 * @param {string} markdown
 */
export function previewParts(markdown) {
  const { parts, definitions } = splitParts(markdown);
  if (parts.every((p) => p.kind === "markdown") || !definitions.length) return parts;
  const block = definitions.join("\n");
  return parts.map((p) => {
    if (p.kind !== "markdown") return p;
    if (p.openAt === undefined) return { kind: "markdown", text: `${p.text}\n\n${block}` };
    const lines = p.text.split("\n");
    return { kind: "markdown", text: [...lines.slice(0, p.openAt), "", block, "", ...lines.slice(p.openAt)].join("\n") };
  });
}

/**
 * diagramArgs are herdr-tools' arguments to render a diagram into the file out
 * (written whole: copies read the cache at any time). browser keeps the text as
 * text, for a browser. `--` ends the flags, so a source that starts with "-"
 * (front matter: `---`) stays the source.
 * @param {"light" | "dark"} appearance @param {string} source
 * @param {{out: string, browser?: boolean}} options
 */
export function diagramArgs(appearance, source, { out, browser = false }) {
  return ["diagram", "-appearance", appearance, ...(browser ? ["-browser"] : []), "-out", out, "--", source];
}

// The preview's widths: "page", a column of PAGE_WIDTH at most, centered;
// "full", the pane's width.
export const WIDTHS = ["page", "full"];
export const PAGE_WIDTH = 900;

/**
 * columnWidth is the preview column's width (padding included) in a pane of
 * paneWidth for a width mode; null when the pane is not measured yet.
 * @param {"page" | "full"} mode @param {number | null} paneWidth
 */
export function columnWidth(mode, paneWidth) {
  if (!WIDTHS.includes(mode)) throw new Error(`width mode ${mode}: use ${WIDTHS.join(" or ")}`);
  if (paneWidth === null) return mode === "page" ? PAGE_WIDTH : null;
  return mode === "page" ? Math.min(paneWidth, PAGE_WIDTH) : paneWidth;
}

// The full-screen viewer draws PNGs: Herdr draws an SVG at its drawn size and
// draws nothing for one about 15000 device pixels tall, while it scales a PNG.
// A backdrop of the whole diagram,
// BACKDROP_PX on its longer side, moves and scales with every gesture; once a
// gesture stops, a sharp PNG of the part on screen, drawn at the zoom, goes on
// top. PNG sides stay within RASTER_PX (herdr-tools' MaxRasterSide).
export const BACKDROP_PX = 4096;
export const RASTER_PX = 4096;
// Herdr gives no screen scale: PNGs are drawn for a Retina screen's 2.
export const DEVICE_SCALE = 2;
export const ZOOM_STEP = 1.25;
export const MAX_ZOOM = 8;
const MIN_ZOOM = 0.1;

/**
 * zoomLimits are the scales a diagram of size can be drawn at in a box: fit
 * (all of it in the box, never larger than 100%) and max (MAX_ZOOM).
 * @param {{width: number, height: number}} size @param {{width: number, height: number}} box
 */
export function zoomLimits(size, box) {
  const fit = Math.min(1, box.width / size.width, box.height / size.height);
  return { fit: Math.max(MIN_ZOOM, fit), max: MAX_ZOOM };
}

/**
 * pngArgs are herdr-tools' arguments for a PNG of a diagram into the file out:
 * all of it with its longer side at max pixels, or a region (x, y, width,
 * height in the diagram's viewBox units) at px pixels.
 * @param {"light" | "dark"} appearance @param {string} source
 * @param {{out: string, max?: number, region?: {x: number, y: number, width: number, height: number}, px?: {width: number, height: number}}} options
 */
export function pngArgs(appearance, source, { out, max, region, px }) {
  const size = region
    ? ["-region", [region.x, region.y, region.width, region.height].map((n) => Number(n.toFixed(3))).join(","), "-px", `${px.width}x${px.height}`]
    : ["-max", String(max)];
  return ["diagram", "-appearance", appearance, "-png", ...size, "-out", out, "--", source];
}

/**
 * sharpRegion is the part of the diagram on screen and the PNG size that draws
 * it sharp at scale, or null when the backdrop is sharp enough there. view is
 * the diagram's viewBox; pan, where its origin is drawn in the box.
 * @param {{x: number, y: number}} pan @param {number} scale @param {{width: number, height: number}} box
 * @param {{x: number, y: number, width: number, height: number}} view
 */
export function sharpRegion(pan, scale, box, view) {
  const backdrop = BACKDROP_PX / Math.max(view.width, view.height); // device pixels per unit
  if (scale * DEVICE_SCALE <= backdrop * 1.05) return null;
  const x0 = Math.max(view.x, view.x - pan.x / scale), y0 = Math.max(view.y, view.y - pan.y / scale);
  const x1 = Math.min(view.x + view.width, view.x + (box.width - pan.x) / scale);
  const y1 = Math.min(view.y + view.height, view.y + (box.height - pan.y) / scale);
  if (x1 <= x0 || y1 <= y0) return null;
  const region = { x: x0, y: y0, width: x1 - x0, height: y1 - y0 };
  const k = Math.min(scale * DEVICE_SCALE, RASTER_PX / region.width, RASTER_PX / region.height);
  return { region, px: { width: Math.max(1, Math.round(region.width * k)), height: Math.max(1, Math.round(region.height * k)) } };
}

/**
 * clampPan keeps a drawn diagram (content: its drawn size) in a box: centered
 * on an axis where it is smaller than the box, else with no gap at either edge.
 * pan is the diagram's top-left corner in the box.
 * @param {{x: number, y: number}} pan @param {{width: number, height: number}} content
 * @param {{width: number, height: number}} box
 */
export function clampPan(pan, content, box) {
  const axis = (at, size, room) => (size <= room ? (room - size) / 2 : Math.min(0, Math.max(room - size, at)));
  return { x: axis(pan.x, content.width, box.width), y: axis(pan.y, content.height, box.height) };
}

/**
 * zoomAround is the pan that keeps the diagram's point under `point` (in the
 * box) where it was when the scale goes from scale to next.
 * @param {{x: number, y: number}} pan @param {number} scale @param {number} next
 * @param {{x: number, y: number}} point
 */
export function zoomAround(pan, scale, next, point) {
  const k = next / scale;
  return { x: point.x - (point.x - pan.x) * k, y: point.y - (point.y - pan.y) * k };
}

/**
 * zoomBy is the scale one step in (+1) or out (-1) from scale, within
 * [MIN_ZOOM, max].
 * @param {number} scale @param {1 | -1} direction @param {number} max
 */
export function zoomBy(scale, direction, max) {
  const next = direction > 0 ? scale * ZOOM_STEP : scale / ZOOM_STEP;
  return Math.min(max, Math.max(MIN_ZOOM, next));
}

/**
 * appearanceOf is the diagram look for a background color (#rgb, #rgba,
 * #rrggbb or #rrggbbaa): dark on a dark background, by its relative luminance
 * (WCAG). Herdr's themes give every color as #rrggbb (its AGENTS.md: themes);
 * another form is a broken contract, and throws.
 * @param {string} background
 * @returns {"light" | "dark"}
 */
export function appearanceOf(background) {
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(background);
  if (!m) throw new Error(`not a hex color: ${background}`);
  const hex = m[1].length <= 4 ? [...m[1].slice(0, 3)].map((c) => c + c).join("") : m[1].slice(0, 6);
  const [r, g, b] = [0, 2, 4].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b < 0.5 ? "dark" : "light";
}

/**
 * diagramKey names a diagram's file in the cache: its source and look. A
 * 53-bit hash of each (cyrb53) and the length make a clash practically nil.
 * @param {string} source @param {"light" | "dark"} appearance
 */
export function diagramKey(source, appearance) {
  return `${hash53(`${RENDERER}\0${source}`).toString(36)}-${source.length.toString(36)}-${appearance}`;
}

function hash53(text, seed = 0) {
  let h1 = 0xdeadbeef ^ seed, h2 = 0x41c6ce57 ^ seed;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    h1 = Math.imul(h1 ^ c, 2654435761);
    h2 = Math.imul(h2 ^ c, 1597334677);
  }
  h1 = Math.imul(h1 ^ (h1 >>> 16), 2246822507) ^ Math.imul(h2 ^ (h2 >>> 13), 3266489909);
  h2 = Math.imul(h2 ^ (h2 >>> 16), 2246822507) ^ Math.imul(h1 ^ (h1 >>> 13), 3266489909);
  return 4294967296 * (2097151 & h2) + (h1 >>> 0);
}

/**
 * svgSize is an SVG's own size from its root's viewBox (the renderer gives
 * width="100%"), or null.
 * @param {string} svg
 * @returns {{width: number, height: number} | null}
 */
export function svgSize(svg) {
  const root = /<svg\b[^>]*>/i.exec(svg)?.[0];
  const box = root && /\bviewBox\s*=\s*["']\s*[-\d.e]+[\s,]+[-\d.e]+[\s,]+([\d.e]+)[\s,]+([\d.e]+)\s*["']/i.exec(root);
  if (!box) return null;
  const width = Number(box[1]), height = Number(box[2]);
  return width > 0 && height > 0 ? { width, height } : null;
}

/**
 * fitWidth scales a size down to at most maxWidth, keeping its proportions;
 * a diagram is never drawn larger than it is.
 * @param {{width: number, height: number}} size @param {number} maxWidth
 */
export function fitWidth(size, maxWidth) {
  const scale = Math.min(1, Math.max(0, maxWidth) / size.width);
  return { width: Math.round(size.width * scale), height: Math.round(size.height * scale) };
}

/**
 * pruneIndex splits the cache index ({file: last use in ms}) into what stays
 * and the files to delete: unused for CACHE_DAYS. Files on disk the index
 * does not know (another copy wrote them) stay, as used now.
 * @param {Record<string, number>} index @param {string[]} files @param {number} now
 */
export function pruneIndex(index, files, now) {
  const keep = {}, remove = [];
  for (const file of files) {
    const used = index[file] ?? now;
    if (now - used > CACHE_DAYS * 86_400_000) remove.push(file);
    else keep[file] = used;
  }
  return { keep, remove };
}
