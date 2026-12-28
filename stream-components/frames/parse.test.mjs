import test from 'node:test';
import assert from 'node:assert/strict';
import { parseMessage } from './parse.mjs';

function frame(id, ref, payload, format = 0) {
  const data = Buffer.from(payload);
  const label = Buffer.from(ref, 'ascii');
  const header = Buffer.alloc(16 + label.length);
  header.writeBigUInt64LE(id);
  header[10] = label.length;
  label.copy(header, 11);
  header[11 + label.length] = format;
  header.writeUInt32LE(data.length, 12 + label.length);
  return Buffer.concat([header, data]);
}

test('multiple frames retain 64-bit IDs and UTF-8 payloads', () => {
  const first = frame(9007199254740993n, 'one', '{"label":"café"}');
  const second = frame(2n, 'two', '[]');
  const rows = parseMessage(Buffer.concat([first, second]));
  assert.deepEqual(rows, [
    { messageId: '9007199254740993', refId: 'one', payloadFormat: 0, payload: { label: 'café' } },
    { messageId: '2', refId: 'two', payloadFormat: 0, payload: [] }
  ]);
});

test('all truncation points fail instead of returning partial results', () => {
  const full = frame(1n, 'long-reference', '{"ok":true}');
  for (let length = 1; length < full.length; length++) {
    assert.throws(() => parseMessage(full.subarray(0, length)), RangeError);
  }
  assert.throws(() => parseMessage(Buffer.concat([full, full.subarray(0, 1)])), RangeError);
  assert.deepEqual(parseMessage(Buffer.alloc(0)), []);
  assert.throws(() => parseMessage('bad input'), TypeError);
});

test('opaque payloads report their length and malformed JSON falls back to text', () => {
  assert.deepEqual(parseMessage(frame(1n, 'a', [7, 4, 2], 1))[0].payload, { binary: true, size: 3 });
  assert.equal(parseMessage(frame(1n, 'b', '{oops'))[0].payload, '{oops');
});

test('a forged length cannot read past the frame buffer', () => {
  const input = frame(3n, '', '{}');
  input.writeUInt32LE(0xffffffff, 12);
  assert.throws(() => parseMessage(input), /Incomplete payload/);
});
