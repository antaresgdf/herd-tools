// Has Herdr changed a shipped mod since its clone was made? installed.json
// lists the hashes of the shipped files; a clone's mod.json kept the ones it
// was made from. No "herdr" import here: vendor.mjs and node tests load it.

// drift names the files that were added, changed or removed.
export function drift(recorded, current) {
  const names = new Set([...Object.keys(recorded ?? {}), ...Object.keys(current ?? {})]);
  return [...names].filter((n) => (recorded ?? {})[n] !== (current ?? {})[n]).sort();
}

// staleClones lists the clones whose shipped mod changed.
// clones: shipped -> clone; manifests: clone -> its mod.json; installed: installed.json.
export function staleClones(clones, manifests, installed) {
  const out = [];
  for (const [from, to] of Object.entries(clones)) {
    const recorded = manifests[to]?.cloned_from;
    const files = drift(recorded?.files, installed?.[from]);
    if (!recorded || files.length) out.push({ from, to, version: recorded?.version ?? null, files });
  }
  return out;
}
