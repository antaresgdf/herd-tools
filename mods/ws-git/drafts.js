// The texts a person types on a repository's screens (commit message, tag,
// origin). The fields are one set, made in the panel's init; each repository
// of a project on a machine has its own texts in them, kept while another's show.
export class Drafts {
  // inputs: name -> text state.
  constructor(inputs) {
    this.inputs = inputs;
    this.key = null; // the repository whose texts are in the fields
    this.kept = new Map(); // key -> {name: text} of the others
  }

  // show puts the texts of key in the fields. For event handlers: it sets the fields.
  show(key) {
    if (key === this.key) return;
    if (this.key !== null) {
      this.kept.set(this.key, Object.fromEntries(Object.entries(this.inputs).map(([name, input]) => [name, input.value()])));
    }
    const texts = this.kept.get(key) ?? {};
    this.kept.delete(key);
    this.key = key;
    for (const [name, input] of Object.entries(this.inputs)) input.set_value(texts[name] ?? "");
  }

  value(key, name) {
    return key === this.key ? this.inputs[name].value() : this.kept.get(key)?.[name] ?? "";
  }

  // set is for what ends later (a commit, the agent's message): key may not be shown any more.
  set(key, name, text) {
    if (key === this.key) this.inputs[name].set_value(text);
    else this.kept.set(key, { ...this.kept.get(key), [name]: text });
  }
}
