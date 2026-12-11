// Generated from shared/contracts.js by tools/sync-shared.mjs: edit that file, then run make sync-shared.
// Names more than one part of herdr-tools relies on: the mods' names, the
// layout's block ids and the shared keys mods read from each other.
// tools/contracts.test.mjs checks them against layouts/ and mods/.
// No "herdr" import here: node tests load this file.

export const MODS = Object.freeze({
  code: "code",
  wsGit: "ws-git",
  agents: "herdr-agents",
  sidebar: "sheet-side-ws",
});

// Block ids in layouts/herdr-ws.json that mods show, resize or select.
export const BLOCKS = Object.freeze({
  codePanel: "code", // in the "panel-body" stack
  codeButton: "code-button",
  reposPanel: "ws-git", // in the "panel-body" stack
  reposButton: "ws-button",
  panel: "panel", // the column the panels share; hidden when no panel shows
  panelBody: "panel-body", // the stack of panels inside it
});

export const KEYS = Object.freeze({
  // The panel buttons the tab strip shows, in order (Herdr's own key).
  panels: "workspace.panels",
  // The sidebar records each space's ws project: {spaceId: {project, task, group}}.
  wsSpaces: "ws.spaces",
  // When a project's repositories last changed (ws-git), so the sidebar checks again.
  composeChanged: "ws.compose.at",
  // herdr-tools installs a mod started (env.js), so the others stay quiet: {machine: ms}.
  installing: "herdr-tools.installing",
});
