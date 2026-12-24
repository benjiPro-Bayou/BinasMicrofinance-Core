import 'server-only';

const known = ['dev', 'test', 'training', 'live'] as const;
export type Environment = (typeof known)[number];

/** Which copy of the system this is. A portal without the setting does not work, instead of guessing. */
export function environment(): Environment {
  const value = process.env.BINAS_ENVIRONMENT as Environment;
  if (!known.includes(value)) throw new Error('BINAS_ENVIRONMENT must be dev, test, training or live');
  return value;
}
