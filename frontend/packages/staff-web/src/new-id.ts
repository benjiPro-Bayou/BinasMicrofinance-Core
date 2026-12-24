import { newRequestNumber } from '@binas/api-client';

/** The number of a new record: also a UUID of version 7, made here so that a second try finds the same record. */
export const newId = () => newRequestNumber();
