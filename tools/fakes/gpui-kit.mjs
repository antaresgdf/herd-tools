// A stand-in for Herdr's "gpui-kit" in node tests that load a view's module: elements are not drawn here.
const element = () => new Proxy({}, { get: (_t, key) => (key === "then" ? undefined : () => element()) });
export const div = element;
export const svg = element;
export const image = element;
export class View {}
export const PathBuilder = { new: element };
