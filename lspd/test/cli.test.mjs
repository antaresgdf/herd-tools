import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { promisify } from 'node:util';
import { CLI_PATH } from '../src/paths.mjs';
import { isAlive, readState, withLock, writeStateAtomic } from '../src/statefile.mjs';
import { Client, fakeSpec, makeTempDir, removeDir, tempDir, waitUntil } from './helpers.mjs';

const run = promisify(execFile);

function cliEnv(t) {
  const dir = makeTempDir();
  fs.mkdirSync(path.join(dir, 'project', '.git'), { recursive: true });
  const env = {
    ...process.env,
    XDG_STATE_HOME: path.join(dir, 'state'),
    HERDR_CODE_LSP_SERVERS: JSON.stringify([fakeSpec(path.join(dir, 'fake.log'))]),
  };
  const cli = async (command) => JSON.parse((await run(process.execPath, [CLI_PATH, command], { env })).stdout);
  t.after(async () => {
    await cli('stop');
    removeDir(dir);
  });
  return { dir, env, cli, stateFile: path.join(dir, 'state', 'herdr-tools', 'lspd.json') };
}

test('concurrent ensure calls start exactly one daemon', async (t) => {
  const { dir, cli, stateFile } = cliEnv(t);
  const results = await Promise.all(Array.from({ length: 6 }, () => cli('ensure')));
  for (const r of results) assert.deepEqual(r, results[0]);
  const state = readState(stateFile);
  assert.equal(state.port, results[0].port);
  assert.equal(state.token, results[0].token);
  assert.equal(fs.statSync(stateFile).mode & 0o777, 0o600);
  assert.ok(!fs.existsSync(path.join(dir, 'state', 'herdr-tools', 'lspd.lock')), 'lock released');

  // The daemon uses the server table from HERDR_CODE_LSP_SERVERS.
  const client = await Client.connect(t, results[0]);
  const file = path.join(dir, 'project', 'a.fake');
  assert.deepEqual(await client.call('open', { path: file, languageId: 'fake', text: 'x' }), {
    server: 'fake',
    root: path.join(dir, 'project'),
  });
  const s = await cli('status');
  assert.equal(s.running, true);
  assert.equal(s.pid, state.pid);
  assert.equal(s.clients, 1);
  await waitUntil(async () => (await cli('status')).servers[0]?.state === 'ready', { what: 'fake server ready' });

  // A second ensure reuses the daemon.
  assert.deepEqual(await cli('ensure'), results[0]);

  client.close();
  assert.deepEqual(await cli('stop'), { stopped: true });
  assert.equal(isAlive(state.pid), false);
  assert.equal(fs.existsSync(stateFile), false);
  assert.deepEqual(await cli('status'), { running: false });
  assert.deepEqual(await cli('stop'), { stopped: false });
});

test('connect gives a running daemon\'s port and token and starts none', async (t) => {
  const { cli } = cliEnv(t);
  assert.deepEqual(await cli('connect'), { running: false });
  assert.deepEqual(await cli('status'), { running: false }, 'connect started no daemon');
  const info = await cli('ensure');
  assert.deepEqual(await cli('connect'), { running: true, ...info });
});

test('ensure replaces a dead daemon and breaks a stale lock', async (t) => {
  const { dir, cli, stateFile } = cliEnv(t);
  const deadPid = await deadProcessPid();
  writeStateAtomic(stateFile, { port: 1, token: 'old', pid: deadPid });
  fs.writeFileSync(path.join(dir, 'state', 'herdr-tools', 'lspd.lock'), `${deadPid} abc`);
  const info = await cli('ensure');
  assert.notEqual(info.token, 'old');
  assert.notEqual(readState(stateFile).pid, deadPid);
});

test('withLock serializes holders', async (t) => {
  const lock = path.join(tempDir(t), 'x.lock');
  let inside = 0;
  let most = 0;
  await Promise.all(
    Array.from({ length: 5 }, () =>
      withLock(lock, async () => {
        inside++;
        most = Math.max(most, inside);
        await new Promise((resolve) => setTimeout(resolve, 20));
        inside--;
      }),
    ),
  );
  assert.equal(most, 1);
  assert.equal(fs.existsSync(lock), false);
});

async function deadProcessPid() {
  const { stdout } = await run(process.execPath, ['-e', 'console.log(process.pid)']);
  return Number(stdout.trim());
}

test('herdr-tools names the daemon\'s files after the release', async () => {
  const { statePaths } = await import('../src/paths.mjs');
  const named = statePaths({ XDG_STATE_HOME: '/s', HERDR_TOOLS_LSPD_NAME: 'lspd-1.2.3' });
  assert.deepEqual([named.state, named.lock, named.log], ['/s/herdr-tools/lspd-1.2.3.json', '/s/herdr-tools/lspd-1.2.3.lock', '/s/herdr-tools/lspd-1.2.3.log']);
  assert.equal(statePaths({ XDG_STATE_HOME: '/s' }).state, '/s/herdr-tools/lspd.json');
});

test('/id tells the daemon by a hash of its token, without the token', async (t) => {
  const { cli } = cliEnv(t);
  const info = await cli('ensure');
  const { createHash } = await import('node:crypto');
  const res = await fetch(`http://127.0.0.1:${info.port}/id`);
  assert.equal(res.status, 200);
  assert.deepEqual(await res.json(), { id: createHash('sha256').update(info.token).digest('hex').slice(0, 16) });
  assert.equal((await fetch(`http://127.0.0.1:${info.port}/status`)).status, 401, 'the rest still needs the token');
});
