import type { Account, Accounts, Card, Cards, Input } from '@binas/client-parts';
import { mine } from './state';
import { useMine } from './kit';

/** An own account with the name and the color that the client gave it in the app or here. */
export type Own = Account & { card?: Card };
export const useAccounts = () => {
  const accounts = useMine<Accounts>('/accounts');
  const cards = useMine<Cards>('/cards');
  const list = cards.data?.items ?? [];
  const at = (a: Account) => { const n = list.findIndex((c) => c.account.id === a.id); return n < 0 ? list.length : n; };
  const own = (accounts.data?.items ?? []).map((a): Own => { const card = list.find((c) => c.account.id === a.id); return { ...a, product: card?.name ?? a.product, card }; }).sort((a, b) => at(a) - at(b));
  return { accounts, cards, own, today: accounts.data?.today };
};
export const saveCards = (items: Card[], default_id?: string) => mine('PUT', '/cards', { default_id, items: items.map((c) => ({ account_id: c.account.id, name: c.name, color: c.color, hidden: c.hidden, pays: c.pays })) } satisfies Input['cards']);
/** What can pay, the usual one first. */
export function usePayers() {
  const { accounts, cards, own } = useAccounts();
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active' && a.card?.pays);
  return { can, usual: can.find((a) => a.id === cards.data?.default_id), accounts, error: accounts.error || cards.error, ready: !!accounts.data && !!cards.data };
}
export const hrefOf = (a: Account) => (a.kind === 'loan' ? `/loans/${a.id}` : `/accounts/${a.id}`);
