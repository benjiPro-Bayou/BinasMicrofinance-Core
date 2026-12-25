import assert from 'node:assert/strict';
import { test } from 'node:test';
import { channelsOf, filled, fromField, placesOf, toField, whoOf } from './words';

test('many offices become a number', () => {
  const some = (n: number) => ['Bole', 'Merkato', 'Adama', 'Hawassa', 'Dire Dawa'].slice(0, n).map((name) => ({ name }));
  assert.equal(placesOf(some(1)), 'Bole');
  assert.equal(placesOf(some(3)), 'Bole, Merkato, Adama');
  assert.equal(placesOf(some(5)), 'Bole, Merkato and 3 more');
});

test('without a choice all channels count', () => {
  assert.equal(channelsOf(), 'All channels');
  assert.equal(channelsOf(['teller', 'app']), 'Branch staff, Client app');
});

test('a day and time goes into its field and back', () => {
  const moment = new Date(2026, 11, 26, 8, 5).toISOString();
  assert.equal(toField(moment), '2026-12-26T08:05');
  assert.equal(fromField('2026-12-26T08:05'), moment);
  assert.equal(toField(), '');
  assert.equal(fromField(''), undefined);
});

test('who a block touches', () => {
  assert.equal(whoOf({ who: 'all' }), 'All clients');
  assert.equal(whoOf({ who: 'product', product: { id: 'x', name: 'Compulsory savings' } }), 'Clients with Compulsory savings');
  assert.equal(whoOf({ who: 'level', client_level: 'Phone only' }), 'Clients with the level Phone only');
});

test('the text of a block says the end and the number', () => {
  assert.equal(filled('Until [until]. Call [phone].', '26 Dec', '+251 11 000'), 'Until 26 Dec. Call +251 11 000.');
});
