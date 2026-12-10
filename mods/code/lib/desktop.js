// How this computer's desktop opens a link or shows a file, per platform.
// No "herdr" import here: node tests load this file.

/**
 * The command that opens target (a URL or path) with the desktop, or shows a
 * file in its folder (reveal). Null where the platform has none.
 * @param {string} platform window().platform: "macos", "linux" or "windows"
 * @param {string} target
 * @param {boolean} [reveal]
 * @returns {[string, string[]] | null}
 */
export function openCommand(platform, target, reveal = false) {
  if (platform === "macos") return ["open", reveal ? ["-R", target] : [target]];
  // xdg-open has no "select the file": it opens the folder the file is in.
  if (platform === "linux") return ["xdg-open", [reveal ? target.replace(/\/[^/]*\/?$/, "") || "/" : target]];
  return null;
}

/** The menu label of reveal on the platform. */
export function revealLabel(platform) {
  return platform === "macos" ? "Reveal in Finder" : "Open Containing Folder";
}
