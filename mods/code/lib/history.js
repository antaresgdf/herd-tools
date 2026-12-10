// Go Back / Go Forward through places, as VS Code's navigation history:
// every jump (open file, go to definition, a search result, go to line)
// records where the cursor was before it.

const LIMIT = 50;

export function empty() {
  return { back: [], forward: [] };
}

const same = (a, b) => a && b && a.path === b.path && Math.abs(a.line - b.line) < 2;

// record notes `from` (the place before a jump). The forward list ends.
export function record(state, from) {
  if (!from) return state;
  if (same(state.back[state.back.length - 1], from)) return { back: state.back, forward: [] };
  return { back: [...state.back, from].slice(-LIMIT), forward: [] };
}

// back returns {state, to}: the place to go and the state after going,
// with `current` moved to the forward list; to is null when nothing is left.
export function back(state, current) {
  const back = state.back.slice();
  let to = back.pop();
  while (to && same(to, current)) to = back.pop();
  if (!to) return { state, to: null };
  return { state: { back, forward: current ? [...state.forward, current] : state.forward }, to };
}

export function forward(state, current) {
  const forward = state.forward.slice();
  const to = forward.pop();
  if (!to) return { state, to: null };
  return { state: { back: current ? [...state.back, current].slice(-LIMIT) : state.back, forward }, to };
}

// dropPath forgets places in a closed or deleted file.
export function dropPath(state, path) {
  const keep = (p) => p.path !== path;
  return { back: state.back.filter(keep), forward: state.forward.filter(keep) };
}
