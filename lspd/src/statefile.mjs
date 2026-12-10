// The state file `{port, token, pid}` and the lock that keeps `ensure` from
// starting two daemons.
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';

export function readState(file) {
  let raw;
  try {
    raw = fs.readFileSync(file, 'utf8');
  } catch (err) {
    if (err.code === 'ENOENT') return null;
    throw err;
  }
  try {
    const state = JSON.parse(raw);
    return Number.isInteger(state?.port) && typeof state.token === 'string' && Number.isInteger(state.pid) ? state : null;
  } catch {
    return null;
  }
}

/** Writes `data` as JSON through a temporary file and a rename, mode 0600. */
export function writeStateAtomic(file, data) {
  fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
  const tmp = `${file}.${process.pid}.${crypto.randomBytes(4).toString('hex')}.tmp`;
  const fd = fs.openSync(tmp, 'wx', 0o600);
  try {
    fs.writeSync(fd, JSON.stringify(data));
    fs.fsyncSync(fd);
  } finally {
    fs.closeSync(fd);
  }
  fs.renameSync(tmp, file);
}

/** Removes the state file only while it still names `pid`. */
export function removeStateOf(file, pid) {
  if (readState(file)?.pid !== pid) return;
  fs.rmSync(file, { force: true });
}

export function isAlive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    return err.code === 'EPERM';
  }
}

// A lock file that is still empty is being written by its creator; it only
// counts as stale when it stays empty this long.
const EMPTY_LOCK_GRACE_MS = 5000;

/**
 * Runs `fn` holding an exclusive lock file (created with O_EXCL). A lock whose
 * owner pid is dead is stale and gets broken.
 */
export async function withLock(file, fn, { timeoutMs = 15_000, pollMs = 50 } = {}) {
  fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
  const content = `${process.pid} ${crypto.randomBytes(8).toString('hex')}`;
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    if (tryCreate(file, content)) break;
    const owner = readLock(file);
    if (owner && isStale(owner)) {
      breakStale(file, owner.raw);
      continue;
    }
    if (Date.now() > deadline) throw new Error(`lock ${file} is held by pid ${owner?.pid ?? '?'}`);
    await sleep(pollMs);
  }
  try {
    return await fn();
  } finally {
    if (readLock(file)?.raw === content) fs.rmSync(file, { force: true });
  }
}

function tryCreate(file, content) {
  let fd;
  try {
    fd = fs.openSync(file, 'wx', 0o600);
  } catch (err) {
    if (err.code === 'EEXIST') return false;
    throw err;
  }
  try {
    fs.writeSync(fd, content);
  } finally {
    fs.closeSync(fd);
  }
  return true;
}

function readLock(file) {
  try {
    const raw = fs.readFileSync(file, 'utf8');
    const mtimeMs = fs.statSync(file).mtimeMs;
    return { raw, pid: Number.parseInt(raw, 10), mtimeMs };
  } catch (err) {
    if (err.code === 'ENOENT') return null;
    throw err;
  }
}

function isStale(owner) {
  if (owner.raw === '') return Date.now() - owner.mtimeMs > EMPTY_LOCK_GRACE_MS;
  return !Number.isInteger(owner.pid) || !isAlive(owner.pid);
}

/**
 * Moves the stale lock aside atomically and checks that it is the one that
 * was judged stale; a lock someone took in between is put back.
 */
function breakStale(file, staleRaw) {
  const aside = `${file}.${process.pid}.${crypto.randomBytes(4).toString('hex')}.stale`;
  try {
    fs.renameSync(file, aside);
  } catch (err) {
    if (err.code === 'ENOENT') return;
    throw err;
  }
  if (fs.readFileSync(aside, 'utf8') !== staleRaw) {
    try {
      fs.linkSync(aside, file);
    } catch (err) {
      if (err.code !== 'EEXIST') throw err;
    }
  }
  fs.rmSync(aside, { force: true });
}
