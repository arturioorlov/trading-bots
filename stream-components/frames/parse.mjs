// A buffer can contain several complete messages. The caller supplies frame boundaries.
export function parseMessage(buffer) {
  if (!Buffer.isBuffer(buffer)) throw new TypeError('Expected a Buffer');
  const messages = [];
  let offset = 0;

  while (offset < buffer.length) {
    if (offset + 16 > buffer.length) throw new RangeError('Incomplete header');

    const messageId = buffer.readBigUInt64LE(offset);
    offset += 8;
    offset += 2;

    const refIdLength = buffer.readUInt8(offset);
    offset += 1;

    if (offset + refIdLength + 5 > buffer.length) throw new RangeError('Incomplete reference');
    const refId = buffer.toString('ascii', offset, offset + refIdLength);
    offset += refIdLength;

    const payloadFormat = buffer.readUInt8(offset);
    offset += 1;

    const payloadSize = buffer.readUInt32LE(offset);
    offset += 4;

    if (payloadSize > buffer.length - offset) throw new RangeError('Incomplete payload');
    const payload = buffer.subarray(offset, offset + payloadSize);
    offset += payloadSize;

    let parsedPayload;
    if (payloadFormat === 0) {
      try {
        parsedPayload = JSON.parse(payload.toString('utf8'));
      } catch {
        parsedPayload = payload.toString('utf8');
      }
    } else {
      parsedPayload = { binary: true, size: payloadSize };
    }

    messages.push({
      messageId: messageId.toString(),
      refId,
      payloadFormat,
      payload: parsedPayload
    });
  }

  return messages;
}
