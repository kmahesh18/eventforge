import assert from 'node:assert/strict';
import { createHmac } from 'node:crypto';
import test from 'node:test';
import { EventForgeClient, verifyWebhookSignature } from './index.js';

test('verifyWebhookSignature validates valid HMAC-SHA256 and rejects tampered payloads', () => {
  const secret = 'whsec_ts_test';
  const ts = '1734160000';
  const payload = JSON.stringify({ event: 'workflow.succeeded' });
  const sig = createHmac('sha256', secret).update(`${ts}.${payload}`).digest('hex');
  const header = `t=${ts},v1=${sig}`;

  assert.equal(verifyWebhookSignature(secret, header, payload), true);
  assert.equal(verifyWebhookSignature('bad-secret', header, payload), false);
  assert.equal(verifyWebhookSignature(secret, header, '{"tampered":true}'), false);
});

test('EventForgeClient initializes cleanly', () => {
  const client = new EventForgeClient({
    apiKey: 'ef_live_test_123',
    baseUrl: 'http://127.0.0.1:8080/',
  });
  assert.ok(client);
});
