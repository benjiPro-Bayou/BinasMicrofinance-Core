/** Languages a client can choose. Only the English texts exist so far. */
export type LanguageId = 'en' | 'fr' | 'am' | 'ti' | 'om' | 'aa' | 'so';
export type Language = { id: LanguageId; own: string; english: string; ready: boolean };

export const LANGUAGES: Language[] = [
  { id: 'en', own: 'English', english: '', ready: true },
  { id: 'fr', own: 'Français', english: 'French', ready: false },
  { id: 'am', own: 'አማርኛ', english: 'Amharic', ready: false },
  { id: 'ti', own: 'ትግርኛ', english: 'Tigrigna', ready: false },
  { id: 'om', own: 'Afaan Oromoo', english: 'Oromic', ready: false },
  { id: 'aa', own: 'Qafar af', english: 'Afar', ready: false },
  { id: 'so', own: 'Soomaali', english: 'Somali', ready: false },
];
export const language = (id: LanguageId) => LANGUAGES.find((x) => x.id === id) ?? LANGUAGES[0]!;
