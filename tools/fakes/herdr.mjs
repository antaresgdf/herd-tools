// A stand-in for Herdr's "herdr" module in node tests: exec goes to the test.
export const fake = (globalThis.__herdrFake ??= { exec: async () => ({ code: 0, stdout: "", stderr: "" }) });
export const checking = () => false;
export const exec = (command, args, options) => fake.exec(command, args, options);
