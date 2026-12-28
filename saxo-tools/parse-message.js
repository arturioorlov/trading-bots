function parseMessage(buffer) {
  const messages = [];
  let offset = 0;

  while (offset < buffer.length) {
    if (offset + 16 > buffer.length) break;

    const messageId = buffer.readBigUInt64LE(offset);
    offset += 8;
    offset += 2; // Reserved

    const refIdLength = buffer.readUInt8(offset);
    offset += 1;

    if (offset + refIdLength + 5 > buffer.length) break;
    const refId = buffer.toString('ascii', offset, offset + refIdLength);
    offset += refIdLength;

    const payloadFormat = buffer.readUInt8(offset);
    offset += 1;

    const payloadSize = buffer.readUInt32LE(offset);
    offset += 4;

    if (payloadSize > buffer.length - offset) break;
    const payload = buffer.slice(offset, offset + payloadSize);
    offset += payloadSize;

    let parsedPayload;
    if (payloadFormat === 0) {
      try {
        parsedPayload = JSON.parse(payload.toString('utf8'));
      } catch (e) {
        parsedPayload = payload.toString('utf8');
      }
    } else {
      parsedPayload = { binary: true, size: payloadSize };
    }

    messages.push({ messageId: messageId.toString(), refId, payloadFormat, payload: parsedPayload });
  }

  return messages;
}

module.exports = parseMessage;
