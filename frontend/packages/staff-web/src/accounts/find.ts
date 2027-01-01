import type { Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { core } from '../core';

/** An account in a search field. The client tells whether money stays with the same one. */
export type AccountChoice = Choice & { client?: string };
const asChoice = (a: Schemas['Account']): AccountChoice => ({ id: a.id, client: a.client.id, name: `${a.number}, ${a.client.name}`, note: `${a.product.name}${a.kind === 'savings' ? `, ${a.currency} ${amount(a.available)} free` : ''}, ${a.office.name}` });

/** Proposals for a search field: accounts by their number or by their owner. */
export const findAccounts = (more: { client?: string; kind?: Schemas['AccountKind']; currency?: string; not?: string } = {}) => async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const { currency, not, ...query } = more;
  const { data } = await core.GET('/accounts', { params: { query: { ...query, search: text || undefined, limit: 20 } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.filter((a) => a.id !== not && a.status !== 'closed' && a.status !== 'withdrawn' && (!currency || a.currency === currency)).slice(0, 8).map(asChoice);
};

/** The account behind the key of a request that was sent back. */
export async function accountOf(id?: string): Promise<AccountChoice | undefined> {
  const { data } = id ? await core.GET('/accounts/{id}', { params: { path: { id } } }) : { data: undefined };
  return data && asChoice(data.account);
}
