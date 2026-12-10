import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { createFileLogger } from '../src/log.mjs';
import { tempDir } from './helpers.mjs';

test('the log rotates past its size and keeps one old file', (t) => {
  const file = path.join(tempDir(t), 'state', 'lspd.log');
  const log = createFileLogger(file, { maxBytes: 200 });
  for (let i = 0; i < 10; i++) log.info(`line ${i} ${'x'.repeat(40)}`);
  assert.ok(fs.statSync(file).size <= 200);
  assert.ok(fs.existsSync(`${file}.1`));
  assert.ok(!fs.existsSync(`${file}.2`));
  assert.match(fs.readFileSync(file, 'utf8'), /INFO line 9/);
  assert.equal(fs.statSync(file).mode & 0o777, 0o600);
});
