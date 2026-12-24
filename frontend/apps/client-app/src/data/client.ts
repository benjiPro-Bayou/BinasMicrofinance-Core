/**
 * The client who uses the preview. Made up. A private build can show another name:
 * put EXPO_PUBLIC_SAMPLE_FIRST, _LAST and _BIRTH in the file .env.local, which git ignores.
 */
const first = process.env.EXPO_PUBLIC_SAMPLE_FIRST || 'Almaz';
const last = process.env.EXPO_PUBLIC_SAMPLE_LAST || 'Tesfaye';

export const CLIENT = {
  first,
  last,
  name: `${first} ${last}`,
  birth: process.env.EXPO_PUBLIC_SAMPLE_BIRTH || '12 Aug 1984',
  user: `${first}.${last}`.toLowerCase(),
  alias: `${first.toLowerCase()}.shop`,
  newAlias: `${first}.${last[0]}`.toLowerCase(),
};
