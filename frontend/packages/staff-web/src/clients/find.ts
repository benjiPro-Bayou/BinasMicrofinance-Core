import type { Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../core';

/** Proposals for a search field: clients that are in use, by name, number, phone or paper. */
export const findClients = (kind?: 'person' | 'company') => async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/clients', { params: { query: { search: text, kind, limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((c) => ({ id: c.id, name: c.name, note: `${c.number}, ${c.office.name}` }));
};

export const findGroups = (kind: Schemas['GroupKind'], more: { center?: string } = {}) => async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { data } = await core.GET('/groups', { params: { query: { kind, search: text, ...more, limit: 8 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map((g) => ({ id: g.id, name: g.name, note: `${g.number}, ${g.office.name}` }));
};

/** The page of a client, a group or a center. */
export const placeOfClient = ({ kind, id }: { kind: string; id: string }) => `/back-office/${kind === 'group' ? 'groups' : kind === 'center' ? 'centers' : 'clients'}/${id}`;
