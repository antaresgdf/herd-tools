// Generated from shared/clone/clonekit.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// How a clone of a shipped mod stays the shipped mod: the names it opens and
// the shared keys it keeps move to the clones, and nothing else changes.
// No "herdr" import here: node tests load this file.

// redirectSpec sends an overlay of a cloned mod to its clone.
// clones: shipped name -> clone name.
export function redirectSpec(spec, clones) {
  const to = spec && typeof spec.mod === "string" ? clones[spec.mod] : undefined;
  return to ? { ...spec, mod: to } : spec;
}

// renameKey moves a shipped mod's own shared keys ("new-menu.agents") to its
// clone ("new-menu-ws.agents"), so the shipped mod and the clone never share
// a cache. Keys of no mod ("workspace.panels") are shared on purpose and stay.
export function renameKey(key, clones) {
  if (typeof key !== "string") return key;
  for (const [from, to] of Object.entries(clones)) {
    if (key.startsWith(`${from}.`)) return `${to}.${key.slice(from.length + 1)}`;
  }
  return key;
}
