'use client';

import type { Tone } from '@binas/ui-web';
import { FindField, SelectField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from './core';
import { useLoad } from './data';
import { useRights } from './me';

export type Account = Schemas['LedgerAccount'];
export type Kind = Schemas['LedgerKind'];
export const kinds: Record<Kind, string> = { asset: 'Asset', liability: 'Liability', equity: 'Equity', income: 'Income', expense: 'Expense' };
export const manuals: Record<Account['manual'], string> = { both: 'Debit and credit', debit: 'Debit only', credit: 'Credit only', none: 'None' };
export const entryKinds: Record<Schemas['LedgerEntryKind'], [string, Tone]> = { manual: ['By hand', 'info'], system: ['System', 'off'], opening: ['Opening', 'info'], reversal: ['Reversal', 'wait'], year_end: ['Year end', 'off'] };
export const cashFlows: Record<Account['cash_flow'], string> = { cash: 'Cash itself', operating: 'Daily work', investing: 'Things bought to keep', financing: 'Own capital and borrowing' };

/** The chart, for those who may see it. For everybody else it is empty. */
export function useChart() {
  const here = useRights().sees('ledger.account.view');
  return useLoad(here ? 'chart' : 'no chart', async (signal) => (here ? core.GET('/ledger/accounts', { signal }) : { data: { items: [] } }));
}
export const accountName = (a?: { code: string; name: string }) => (a ? `${a.code} ${a.name}` : '');
/** Accounts that take this side by hand. */
export const takes = (side: 'debit' | 'credit') => (a: Account) => !a.header && a.status === 'active' && (a.manual === 'both' || a.manual === side);

/** Chooses an account by its code or name. The whole chart is here already, so nothing is asked. */
export function AccountField({ accounts, value, onChange, ...rest }: {
  label: string; accounts: Account[]; value?: string; onChange: (id?: string) => void; required?: boolean; problem?: string; hint?: string; hideLabel?: boolean; placeholder?: string;
}) {
  const chosen = accounts.find((a) => a.id === value);
  return (
    <FindField {...rest} value={chosen && { id: chosen.id, name: accountName(chosen) }} onChange={(c) => onChange(c?.id)} find={async (text) => {
      const words = text.toLowerCase().split(/\s+/);
      return accounts.filter((a) => words.every((w) => accountName(a).toLowerCase().includes(w))).slice(0, 8).map((a) => ({ id: a.id, name: accountName(a), note: kinds[a.kind] }));
    }} />
  );
}

/** Active currencies, the base one first. */
export function useCurrencies() {
  const list = useLoad('currencies', (signal) => core.GET('/currencies', { signal }));
  const base = list.data?.base;
  const items = (list.data?.items ?? []).filter((c) => c.status === 'active').sort((a, b) => Number(b.code === base) - Number(a.code === base));
  return { items, base, decimals: (code: string) => items.find((c) => c.code === code)?.decimals ?? 2 };
}

export const CurrencyField = ({ of, value, onChange, problem }: { of: ReturnType<typeof useCurrencies>; value: string; onChange: (code: string) => void; problem?: string }) => (
  <SelectField label="Currency" required value={value} onChange={(e) => onChange(e.target.value)} problem={problem} options={of.items.map((c) => ({ value: c.code, name: `${c.code} ${c.name}` }))} />
);

export const paymentFields = [
  ['account_number', 'Account number'], ['cheque_number', 'Cheque number'], ['routing_code', 'Routing code'], ['receipt_number', 'Receipt number'], ['bank_number', 'Bank number'],
] as const;

const sources: Record<string, string> = { 'manual.entry': 'Booked by hand', 'manual.reversal': 'Reversed by hand', 'opening.balance': 'Opening balances', 'suspense.added': 'Money not matched yet', 'suspense.solved': 'Money matched', 'provisions.month': 'Provisions for loans', 'provisions.back': 'Provisions taken back' };
/** What happened, in words. */
export const cameFrom = (source: string) => sources[source] ?? source.replaceAll(/[._]/g, ' ');
