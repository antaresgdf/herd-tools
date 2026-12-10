// Opening the Activity tab: the one the shown space already has, else a new one.
import { panes, run, spaces } from "herdr";
import { activityTab } from "./catalog.js";
import { MODS } from "./contracts.js";

export function openActivity() {
  const space = spaces().find((s) => s.active);
  const tab = activityTab(space, panes());
  if (tab) run("tab.select", { id: tab });
  else run("tab.new", { name: "Activity", mod: MODS.agents, props: { view: "activity" } });
}
