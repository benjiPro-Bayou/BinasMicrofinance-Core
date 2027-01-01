import assert from 'node:assert/strict';
import { test } from 'node:test';
import { TEXTS, isLanguage, setLanguage, t } from './index';
import { usedTexts } from './used';

const used = usedTexts();
const places = (s: string) => [...s.matchAll(/\{\w+\}/g)].map(String).sort();

for (const [id, texts] of Object.entries(TEXTS)) {
  // A language is either complete or not there at all. Half of one would mix two languages on a page.
  if (!Object.keys(texts).length) { test(`${id} is not offered`, () => assert.equal(isLanguage(id), false)); continue; }
  test(`${id} has every text of the app and nothing else`, () => {
    assert.deepEqual(used.filter((x) => !texts[x]?.trim()), []);
    assert.deepEqual(Object.keys(texts).filter((x) => !used.includes(x)), []);
  });
  test(`${id} keeps what is filled in`, () => assert.deepEqual(used.filter((x) => `${places(x)}` !== `${places(texts[x]!)}`), []));
}

test('a text comes in the language of the app', () => {
  setLanguage('fr');
  assert.equal(t('Hello {name}.', { name: 'Almaz' }), 'Bonjour Almaz.');
  setLanguage('en');
  assert.equal(t('Hello {name}.', { name: 'Almaz' }), 'Hello Almaz.');
});
