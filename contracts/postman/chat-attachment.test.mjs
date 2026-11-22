import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const read = name => JSON.parse(readFileSync(new URL(`../${name}`, import.meta.url), 'utf8'));
test('chat attachment limits and extensions match the shared upload contract', () => {
  assert.deepEqual(read('chat-attachment.json'), {
    maxPerMessage: 20, maxPerConversation: 100, maxFileBytes: 104857600,
    extensions: read('kb-upload.json').extensions,
    inlineMaxTokens: 20000, charsPerToken: 4, urlScheme: 'attachment:',
  });
});

test('attachment tokens carry route-owned conversation scope', () => {
  const vector = read('app-token.json');
  const [valid] = vector.attachment;
  assert.equal(valid.claims.scp, 'attachment:read');
  assert.match(valid.claims.cv, /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/);
  const payload = item => JSON.parse(Buffer.from(item.token.split('.')[1], 'base64url'));
  assert.equal(payload(valid).cv, valid.claims.cv);
  assert.equal(valid.claims.kb, undefined);
  assert.deepEqual(vector.attachmentInvalid.map(item => [payload(item).cv, item.reason]), [
    ['not-a-uuid', 'invalid_claim'], [undefined, 'missing_claim'],
  ]);
});
