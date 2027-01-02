// Minimal unauthenticated STUN binding responder for the disconnected lab only.
// RFC 5389: copy the transaction ID and report the source in XOR-MAPPED-ADDRESS.
const cookie = 0x2112a442;
export function bindingResponse(request, address, port) {
  const octets = address.split('.').map(Number);
  if (request.length < 20 || request.length > 1500 || request.readUInt16BE(0) !== 1 ||
      request.readUInt32BE(4) !== cookie || request.readUInt16BE(2) !== request.length - 20 || request.length % 4 !== 0 ||
      octets.length !== 4 || octets.some(octet => !Number.isInteger(octet) || octet < 0 || octet > 255) ||
      !Number.isInteger(port) || port < 1 || port > 65535) return null;
  const response = Buffer.alloc(32);
  response.writeUInt16BE(0x0101, 0);
  response.writeUInt16BE(12, 2);
  request.copy(response, 4, 4, 20);
  response.writeUInt16BE(0x0020, 20);
  response.writeUInt16BE(8, 22);
  response[25] = 1;
  response.writeUInt16BE(port ^ (cookie >>> 16), 26);
  for (let i = 0; i < 4; i++) response[28 + i] = octets[i] ^ response[4 + i];
  return response;
}
