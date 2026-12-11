// A stand-in for Herdr's "herdr" module in node tests: exec goes to the test.
export const fake = (globalThis.__herdrFake ??= { exec: async () => ({ code: 0, stdout: "", stderr: "" }) });
export const checking = () => false;
export const exec = (command, args, options) => fake.exec(command, args, options);
// Notifications and shared state, kept for the test to read.
fake.notes ??= [];
fake.shared ??= {};
export const notify = (n) => { fake.notes.push(n); return String(fake.notes.length); };
export const shared = (key) => fake.shared[key];
export const setShared = (key, value) => { fake.shared[key] = value; return null; };
