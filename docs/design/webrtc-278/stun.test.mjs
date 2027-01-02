import test from 'node:test';
import assert from 'node:assert/strict';
import { bindingResponse } from './stun.mjs';

const request = Buffer.from('000100002112a44200112233445566778899aabb', 'hex');
test('local STUN replies reflect only a valid request and its source', () => {
  const response = bindingResponse(request, '192.0.2.1', 30000);
  assert.equal(response.toString('hex'), '0101000c2112a44200112233445566778899aabb0020000800015422e112a643');
  assert.equal(bindingResponse(request.subarray(0, 18), '192.0.2.1', 30000), null);
  const malformed = Buffer.from(request);
  malformed[0] = 5;
  assert.equal(bindingResponse(malformed, '192.0.2.1', 30000), null);
  assert.equal(bindingResponse(request, '192.0.2.1', 0), null);
});
