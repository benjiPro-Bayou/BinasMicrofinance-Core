// A table for the people who translate or check: the English text and the one of a language.
//   npm run sheet -w @binas/languages -- aa > afar.csv
import { TEXTS } from './index';
import { usedTexts } from './used';

const texts = TEXTS[process.argv[2] as keyof typeof TEXTS];
if (!texts) { console.error(`Give a language: ${Object.keys(TEXTS).join(', ')}`); process.exit(1); }
const cell = (s: string) => `"${s.replaceAll('"', '""')}"`;
console.log(['English', process.argv[2]!].map(cell).join(','));
for (const x of usedTexts()) console.log([x, texts[x] ?? ''].map(cell).join(','));
