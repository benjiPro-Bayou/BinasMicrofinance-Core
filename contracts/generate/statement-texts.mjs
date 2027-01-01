// Takes the texts of the PDF statement out of the languages of the client app, so that both say the same.
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';

const root = new URL('../../', import.meta.url);
const json = (path) => JSON.parse(readFileSync(new URL(path, root), 'utf8'));
const languages = 'frontend/packages/languages/src/texts/';
const list = json('contracts/texts/statement.json');
const words = {};
for (const file of readdirSync(new URL(languages, root)).sort()) {
  const texts = json(languages + file);
  if (Object.keys(texts).length) words[file.slice(0, -5)] = Object.fromEntries(list.map((x) => [x, texts[x]]));
}
writeFileSync(new URL('backend/client/internal/paper/words.json', root), JSON.stringify(words, null, 1) + '\n');
