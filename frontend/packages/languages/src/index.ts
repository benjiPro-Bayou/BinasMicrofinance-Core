import aa from './texts/aa.json';
import am from './texts/am.json';
import fr from './texts/fr.json';
import om from './texts/om.json';
import so from './texts/so.json';
import ti from './texts/ti.json';

/** The languages of the app. Which of them a client can choose, the institution says. */
export type LanguageId = 'en' | 'fr' | 'am' | 'ti' | 'om' | 'aa' | 'so';
export type Language = { id: LanguageId; own: string; english: string };

const ALL: Language[] = [
  { id: 'en', own: 'English', english: '' },
  { id: 'fr', own: 'Français', english: 'French' },
  { id: 'am', own: 'አማርኛ', english: 'Amharic' },
  { id: 'ti', own: 'ትግርኛ', english: 'Tigrigna' },
  { id: 'om', own: 'Afaan Oromoo', english: 'Oromic' },
  { id: 'aa', own: 'Qafar af', english: 'Afar' },
  { id: 'so', own: 'Soomaali', english: 'Somali' },
];

/** The English text is the key. Every text of the app stands in each of these, a test looks after it.
 * Afar is still empty: it needs a person who speaks it, see README.md. */
export const TEXTS: Record<Exclude<LanguageId, 'en'>, Record<string, string>> = { aa, am, fr, om, so, ti };
/** A language without texts is not shown to anybody, also when the institution offers it. */
export const LANGUAGES = ALL.filter(({ id }) => id === 'en' || Object.keys(TEXTS[id]).length > 0);
export const isLanguage = (id: string): id is LanguageId => LANGUAGES.some((x) => x.id === id);

let now: LanguageId = 'en';
export const setLanguage = (id: LanguageId) => { now = id; };
export const currentLanguage = () => now;

/**
 * A text in the language of the app. What changes stands in braces: t('Hello {name}.', { name }).
 * The first argument is always written out, because the test reads it from the source.
 */
export function t(text: string, values?: Record<string, string | number>): string {
  const own = now === 'en' ? text : TEXTS[now][text] ?? text;
  return values ? own.replace(/\{(\w+)\}/g, (all, name: string) => String(values[name] ?? all)) : own;
}
