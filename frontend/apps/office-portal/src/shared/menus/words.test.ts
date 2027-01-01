import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addTo, flat, itemAt, itemOf, newKey, removeAt, replaceAt, swapAt, tidy, type Item } from './words';

const page = (key: string, more: Partial<Item> = {}): Item => ({ key, opens: 'link', names: { en: key }, icon: 'Link', link: 'https://example.org', ...more });
const items: Item[] = [{ key: 'g', opens: 'group', names: { en: 'G' }, icon: 'House', items: [page('a'), page('b'), page('c')] }, page('d')];
/** As it goes to the core, without what is undefined. */
const sent = (x: Item) => JSON.parse(JSON.stringify(tidy(x))) as Item;
const keys = (list: Item[]) => flat(list).map(({ x, at }) => `${at.join('.')} ${x.key}`).join(', ');

test('finds, changes, moves and removes them at any depth', () => {
  assert.equal(keys(items), '0 g, 0.0 a, 0.1 b, 0.2 c, 1 d');
  assert.equal(itemAt(items, [0, 2])?.key, 'c');
  assert.equal(keys(swapAt(items, [0, 1], -1)), '0 g, 0.0 b, 0.1 a, 0.2 c, 1 d');
  assert.deepEqual(swapAt(items, [0, 0], -1)[0]!.items, items[0]!.items);
  assert.equal(keys(removeAt(items, [0, 0])), '0 g, 0.0 b, 0.1 c, 1 d');
  assert.equal(keys(addTo(items, [0], page('e'))), '0 g, 0.0 a, 0.1 b, 0.2 c, 0.3 e, 1 d');
  assert.equal(keys(replaceAt(items, [0, 2], page('x'))), '0 g, 0.0 a, 0.1 b, 0.2 x, 1 d');
  assert.equal(keys(items), '0 g, 0.0 a, 0.1 b, 0.2 c, 1 d');
});
test('knows which item a problem is about', () => {
  assert.deepEqual(itemOf('items.0.items.2.link'), [0, 2]);
  assert.equal(itemOf('items'), undefined);
});
test('gives each item a key of its own', () => {
  assert.equal(newKey(items, 'School fees!'), 'school-fees');
  assert.equal(newKey(items, 'A'), 'a-2');
  assert.equal(newKey(items, 'ክፍያ'), 'item');
});
test('leaves out what belongs to another kind of item', () => {
  assert.deepEqual(sent(page('a', { screen: '/x', form_id: 'f', who: { roles: [], level: undefined }, service: 'bill', when_off: { hide: false, when_low: true } })), { key: 'a', opens: 'link', names: { en: 'a' }, icon: 'Link', link: 'https://example.org' });
  assert.deepEqual(tidy(page('a', { partner_id: 'p', service: 'bill' })).when_off, { hide: false, when_low: false, texts: {} });
});
