// Herdr's "net" module for mods in node tests, over node's own: a TCP client whose read gives bytes, null at the end.
import { connect as dial } from "node:net";
export const connect = (host, port) => new Promise((resolve, reject) => {
  const socket = dial({ host, port });
  socket.once("error", reject);
  socket.once("connect", () => {
    const chunks = socket[Symbol.asyncIterator]();
    resolve({
      write: (text) => new Promise((done, fail) => { socket.write(text, (e) => (e ? fail(e) : done())); }),
      read: async () => { const { value, done } = await chunks.next(); return done ? null : new Uint8Array(value); },
      close: () => { socket.destroy(); },
    });
  });
});
