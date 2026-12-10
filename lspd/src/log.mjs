// Append-only log file with one rotated copy (`<file>.1`).
import fs from 'node:fs';
import path from 'node:path';

export const MAX_LOG_BYTES = 5 * 1024 * 1024;

export function createFileLogger(file, { maxBytes = MAX_LOG_BYTES } = {}) {
  fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
  let size = fileSize(file);

  const write = (level, parts) => {
    const text = parts.map(formatPart).join(' ');
    const line = `${new Date().toISOString()} ${level} ${text}\n`;
    if (size + Buffer.byteLength(line) > maxBytes && size > 0) {
      fs.renameSync(file, `${file}.1`);
      size = 0;
    }
    fs.appendFileSync(file, line, { mode: 0o600 });
    size += Buffer.byteLength(line);
  };

  return {
    info: (...parts) => write('INFO', parts),
    warn: (...parts) => write('WARN', parts),
    error: (...parts) => write('ERROR', parts),
  };
}

/** A logger that drops everything; for tests and library use. */
export const silentLogger = { info() {}, warn() {}, error() {} };

function fileSize(file) {
  try {
    return fs.statSync(file).size;
  } catch (err) {
    if (err.code === 'ENOENT') return 0;
    throw err;
  }
}

function formatPart(part) {
  if (part instanceof Error) return part.stack ?? String(part);
  if (typeof part === 'string') return part;
  return JSON.stringify(part);
}
