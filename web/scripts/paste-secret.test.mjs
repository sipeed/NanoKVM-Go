import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';

import { checkSecret, isMultiline } from '../src/pages/desktop/menu/keyboard/secret-text.ts';

const component = fs.readFileSync(
  path.resolve(import.meta.dirname, '../src/pages/desktop/menu/keyboard/paste-secret.tsx'),
  'utf8'
);

test('accepts every printable ASCII character', () => {
  const all = Array.from({ length: 95 }, (_, i) => String.fromCharCode(32 + i)).join('');
  assert.equal(checkSecret(all), 'ok');
});

test('refuses text the device would skip or misread', () => {
  assert.equal(checkSecret(''), 'empty');
  for (const value of ['pässword', 'a\u00a0b', '“quoted”', 'a\u0000b', 'a\tb', 'a\nb', '\u007f']) {
    assert.equal(checkSecret(value), 'unsupported');
  }
});

test('refuses a secret over the server limit instead of cutting it off', () => {
  assert.equal(checkSecret('a'.repeat(1024)), 'ok');
  assert.equal(checkSecret('a'.repeat(1025)), 'tooLong');
  assert.doesNotMatch(component, /maxLength/);
});

test('tells a multi-line key from a copied trailing line break', () => {
  assert.equal(isMultiline('token\n'), false);
  assert.equal(isMultiline('token\r\n'), false);
  assert.equal(isMultiline('BEGIN\nbody\nEND\n'), true);
  assert.equal(isMultiline('a\r\nb'), true);
});

test('never reveals or logs the secret', () => {
  assert.match(component, /visibilityToggle=\{false\}/);
  assert.doesNotMatch(component, /console\./);
});
