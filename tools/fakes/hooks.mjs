// Loads mods in node tests: "herdr" and "websocket" resolve to the fakes here.
import { registerHooks } from "node:module";

const FAKES = { herdr: new URL("./herdr.mjs", import.meta.url).href, websocket: new URL("./websocket.mjs", import.meta.url).href };

registerHooks({
  resolve(specifier, context, next) {
    if (FAKES[specifier]) return { url: FAKES[specifier], shortCircuit: true };
    return next(specifier, context);
  },
});
