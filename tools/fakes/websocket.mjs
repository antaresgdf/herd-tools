// A stand-in for Herdr's "websocket" module in node tests.
export const fake = (globalThis.__websocketFake ??= { connect: async () => { throw new Error("no fake socket"); } });
export const WebSocket = { connect: (url) => fake.connect(url) };
