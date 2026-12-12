// CLI side of the daemon: find it, start it, ask it for status, stop it.
import { spawn } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';
import { CLI_PATH } from './paths.mjs';
import { isAlive, readState, removeStateOf, withLock } from './statefile.mjs';

export const START_TIMEOUT_MS = 10_000;
const HTTP_TIMEOUT_MS = 1000;
const STOP_TIMEOUT_MS = 15_000;
const POLL_MS = 50;

async function call(state, method, pathname) {
  const url = `http://127.0.0.1:${state.port}${pathname}?token=${encodeURIComponent(state.token)}`;
  const res = await fetch(url, { method, signal: AbortSignal.timeout(HTTP_TIMEOUT_MS) });
  if (!res.ok) throw new Error(`${method} ${pathname}: HTTP ${res.status}`);
  return res.json();
}

/** The state of a daemon that answers on its port, or null. */
export async function liveState(stateFile) {
  const state = readState(stateFile);
  if (!state) return null;
  try {
    const health = await call(state, 'GET', '/health');
    return health.pid === state.pid ? state : null;
  } catch {
    return null;
  }
}

/** `{port, token}` of the running daemon; starts one when there is none. */
export async function ensure(paths, { env = process.env } = {}) {
  const running = await liveState(paths.state);
  if (running) return connectInfo(running);
  return withLock(paths.lock, async () => {
    const again = await liveState(paths.state);
    if (again) return connectInfo(again);
    return connectInfo(await startDaemonProcess(paths, env));
  });
}

async function startDaemonProcess(paths, env) {
  const child = spawn(process.execPath, [CLI_PATH, 'serve'], { detached: true, stdio: 'ignore', env });
  let exit = null;
  child.once('exit', (code, signal) => {
    exit = signal ?? `code ${code}`;
  });
  child.unref();
  const deadline = Date.now() + START_TIMEOUT_MS;
  while (Date.now() < deadline) {
    if (exit) throw new Error(`daemon exited at start (${exit}), see ${paths.log}`);
    const state = await liveState(paths.state);
    if (state?.pid === child.pid) return state;
    await sleep(POLL_MS);
  }
  child.kill('SIGTERM');
  throw new Error(`daemon did not start in ${START_TIMEOUT_MS / 1000} s, see ${paths.log}`);
}

function connectInfo(state) {
  return { port: state.port, token: state.token };
}

/**
 * connect gives the running daemon's port and token, or {running: false}: it
 * starts none. On another machine the daemon runs in a terminal of hc (a
 * process started by hc exec ends with it), and the mod asks this first.
 */
export async function connect(paths) {
  const state = await liveState(paths.state);
  return state ? { running: true, ...connectInfo(state) } : { running: false };
}

export async function status(paths) {
  const state = await liveState(paths.state);
  if (!state) return { running: false };
  return { running: true, port: state.port, ...(await call(state, 'GET', '/status')) };
}

/** Stops the running daemon and waits for its process to leave. */
export async function stop(paths) {
  const state = readState(paths.state);
  if (!state) return { stopped: false };
  if (!(await liveState(paths.state))) {
    removeStateOf(paths.state, state.pid);
    return { stopped: false };
  }
  await call(state, 'POST', '/shutdown');
  const deadline = Date.now() + STOP_TIMEOUT_MS;
  while (isAlive(state.pid)) {
    if (Date.now() > deadline) throw new Error(`daemon pid ${state.pid} did not exit in ${STOP_TIMEOUT_MS / 1000} s`);
    await sleep(POLL_MS);
  }
  return { stopped: true };
}
