// Generated from shared/clone/herdr.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// The "herdr" module as a clone of a shipped mod sees it. The clone's code is
// the shipped code, unchanged except that it imports this file. Here:
//   - knownAgents() leaves out agents turned off in Agents settings and puts
//     the default agent first (catalog.js);
//   - overlays of cloned mods open their clones (clones.js, written by vendor.mjs);
//   - the shipped mod's own shared keys move to the clone's (clonekit.js), and
//     cached agent lists leave out agents turned off since they were cached.
// Everything else is Herdr's own.
import * as herdr from "herdr";
// @ts-ignore: catalog.js is shared/catalog.js, beside this file only in the mods it is copied into.
import { DEFAULT, DISABLED, visibleAgents, visibleCache } from "./catalog.js";
import { redirectSpec, renameKey } from "./clonekit.js";
import clones from "./clones.js";

export * from "herdr";

export async function knownAgents(options) {
  return visibleAgents(await herdr.knownAgents(options), herdr.shared(DISABLED), herdr.shared(DEFAULT));
}

export function openOverlay(spec) {
  return herdr.openOverlay(redirectSpec(spec, clones));
}

// Shared keys where shipped mods cache knownAgents() per machine.
const AGENT_CACHES = new Set(["new-menu.agents"]);

export function shared(key) {
  const value = herdr.shared(renameKey(key, clones));
  return AGENT_CACHES.has(key) ? visibleCache(value, herdr.shared(DISABLED), herdr.shared(DEFAULT)) : value;
}

export function setShared(key, value) {
  return herdr.setShared(renameKey(key, clones), value);
}
