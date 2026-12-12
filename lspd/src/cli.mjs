#!/usr/bin/env node
// The daemon's CLI, run by herdr-tools lsp: ensure | connect | stop | status | serve
// (serve: the daemon itself, run by ensure, or in a terminal of hc on another machine).
import { connect, ensure, status, stop } from './control.mjs';
import { startDaemon } from './daemon.mjs';
import { createFileLogger } from './log.mjs';
import { statePaths } from './paths.mjs';
import { loadServers } from './registry.mjs';
import { removeStateOf, writeStateAtomic } from './statefile.mjs';

const USAGE = 'usage: herdr-tools lsp ensure | connect | stop | status | serve';

async function serve(paths) {
  const log = createFileLogger(paths.log);
  process.on('uncaughtException', (err) => {
    log.error('uncaught exception:', err);
    removeStateOf(paths.state, process.pid);
    process.exit(1);
  });
  process.on('unhandledRejection', (err) => log.error('unhandled rejection:', err));
  const exit = () => {
    removeStateOf(paths.state, process.pid);
    process.exit(0);
  };
  let daemon;
  try {
    daemon = await startDaemon({ servers: loadServers(), log, onExit: exit });
  } catch (err) {
    log.error('daemon failed to start:', err);
    throw err;
  }
  for (const signal of ['SIGTERM', 'SIGINT', 'SIGHUP']) {
    process.once(signal, () => {
      log.info(`${signal}, exiting`);
      daemon.close().then(exit);
    });
  }
  writeStateAtomic(paths.state, { port: daemon.port, token: daemon.token, pid: process.pid });
}

async function main([command, ...rest]) {
  if (rest.length) throw new Error(USAGE);
  const paths = statePaths();
  switch (command) {
    case 'ensure':
      return print(await ensure(paths));
    case 'connect':
      return print(await connect(paths));
    case 'stop':
      return print(await stop(paths));
    case 'status':
      return print(await status(paths));
    case 'serve':
      return serve(paths);
    default:
      throw new Error(USAGE);
  }
}

function print(value) {
  process.stdout.write(`${JSON.stringify(value)}\n`);
}

main(process.argv.slice(2)).catch((err) => {
  process.stderr.write(`herdr-tools lsp: ${err.message}\n`);
  process.exit(1);
});
