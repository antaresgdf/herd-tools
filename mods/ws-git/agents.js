// Agent profiles of a ws project: which agent, model and effort start new
// tasks and write commit messages (.ws.json agents). ws knows the model and
// effort flags of some agents (`ws agent ls`); other agents start as they are.
import { div } from "gpui-kit";
import { v_flex, h_flex, InputState } from "gpui-base";
import { field, note } from "./ui.js";

// Specs of `ws agent ls -json`: [{key, name, efforts, models}].
/** @typedef {{ key: string, name: string, efforts: string[], models: string[] }} Spec */
/** @typedef {{ agent: string, model?: string, effort?: string }} Profile */

// chip is a small toggle; picked marks the chosen one.
export function chip(t, id, text, picked, onClick) {
  return div().id(id).px(8).h(24).flex().items_center().rounded(6).text_size(11.5)
    .role("radio_button").aria_selected(picked).cursor_pointer()
    .border_1().border_color(picked ? t.accent : t.input).bg(picked ? t.selected : t.background)
    .text_color(picked ? t.foreground : t.muted).hover((s) => s.bg(t.hover))
    .on_click((_e, cx) => { onClick(cx); cx.notify(); })
    .child(text);
}

// ModelEffort edits the model and effort of an agent ws knows the flags of.
// Make it in a constructor or a handler: it holds an InputState.
export class ModelEffort {
  constructor(placeholder = "The agent's default model") {
    this.model = InputState.new({ placeholder });
    this.model.on("change", (_e, cx) => cx.notify());
    this.effort = "";
  }

  /** @param {Profile | null | undefined} p */
  set(p) {
    this.model.set_value(p?.model ?? "");
    this.effort = p?.effort ?? "";
  }

  // profile is the chosen agent with what this holds; specless agents take neither.
  /** @param {string} agent @param {Spec | undefined} spec @returns {Profile} */
  profile(agent, spec) {
    const model = spec ? this.model.value().trim() : "";
    const effort = spec ? this.effort : "";
    return { agent, ...(model ? { model } : {}), ...(effort ? { effort } : {}) };
  }

  /** @param {Spec | undefined} spec */
  render(t, id, spec) {
    if (!spec) return note(t, "ws knows no model or effort flags for this agent: it starts with its own.", t.dim);
    const efforts = ["", ...spec.efforts, ...(this.effort && !spec.efforts.includes(this.effort) ? [this.effort] : [])];
    return v_flex().gap(6)
      .child(h_flex().gap(8).items_center()
        .child(div().w(52).flex_none().text_size(11.5).text_color(t.dim).child("Model"))
        .child(div().flex_1().child(field(t, `${id}-model`, this.model, `Model of ${spec.name}`))))
      .when(spec.models.length > 0, (el) => el.child(h_flex().pl(60).gap(4).flex_wrap()
        .children(spec.models.map((m) => chip(t, `${id}-model-${m}`, m, this.model.value().trim() === m, () => this.model.set_value(m))))))
      .child(h_flex().gap(8).items_center()
        .child(div().w(52).flex_none().text_size(11.5).text_color(t.dim).child("Effort"))
        .child(h_flex().role("radio_group").accessibility_label(`Effort of ${spec.name}`).gap(4).flex_wrap()
          .children(efforts.map((e) => chip(t, `${id}-effort-${e || "default"}`, e || "default", this.effort === e, () => { this.effort = e; })))));
  }
}

// sameProfile compares two profiles, a missing one being null.
export function sameProfile(a, b) {
  return (a?.agent ?? null) === (b?.agent ?? null) && (a?.model ?? "") === (b?.model ?? "") && (a?.effort ?? "") === (b?.effort ?? "");
}
