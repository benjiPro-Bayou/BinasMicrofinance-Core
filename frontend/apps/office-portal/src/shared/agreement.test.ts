import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { test } from 'node:test';
import { servicesOf, type Agreement } from './agreement';
import { makeKey } from './system-key';

test('the services of a system are read from its agreement', () => {
  const a: Agreement = {
    servers: [{ url: 'https://core.example/v1' }],
    paths: {
      '/funds/{id}': { put: {
        operationId: 'saveFund', summary: 'Add or change a fund', parameters: [{ $ref: '#/components/parameters/Id' }, { name: 'Request-Number', in: 'header', required: true, schema: { type: 'string', format: 'uuid' } }],
        requestBody: { content: { 'application/json': { schema: { $ref: '#/components/schemas/Fund' } } } }, responses: { 200: { description: 'Saved' }, 202: { description: 'Waits' } },
      } },
      '/funds': { get: { operationId: 'listFunds', summary: 'Funds', responses: { 200: { content: { 'application/json': { schema: { type: 'object', required: ['items'], properties: { items: { type: 'array', items: { $ref: '#/components/schemas/Fund' } } } } } } } } } },
    },
    components: {
      parameters: { Id: { name: 'id', in: 'path', required: true, schema: { type: 'string', format: 'uuid' } } },
      schemas: { Fund: { type: 'object', required: ['name'], properties: { name: { type: 'string' }, status: { type: 'string', enum: ['active', 'closed'] }, above: { $ref: '#/components/schemas/Fund' } } } },
    },
  };
  const [list, save] = servicesOf(a);
  assert.deepEqual([list!.id, list!.changes, list!.waits], ['listFunds', false, false]);
  assert.deepEqual(list!.gives.slice(0, 3).map((f) => `${f.name}|${f.kind}|${f.needed}`), ['items|List of object|true', 'items[].name|Text|true', 'items[].status|active, closed|false']);
  assert.deepEqual([save!.method, save!.changes, save!.waits], ['PUT', true, true]);
  assert.deepEqual(save!.address.map((f) => f.kind), ['In the address: Key (UUID)', 'Header: Key (UUID)']);
  assert.ok(save!.sends.length < 20, 'a record that holds itself ends');
});

test('a key has its number, a long secret and the fingerprint of the secret', async () => {
  const { id, key, fingerprint } = await makeKey();
  const found = /^binas_([0-9a-f]{32})_([A-Za-z0-9_-]{43})$/.exec(key);
  assert.ok(found);
  assert.equal(found[1], id.replaceAll('-', ''));
  assert.equal(fingerprint, createHash('sha256').update(found[2]!).digest('hex'));
  assert.notEqual(key, (await makeKey()).key);
});
