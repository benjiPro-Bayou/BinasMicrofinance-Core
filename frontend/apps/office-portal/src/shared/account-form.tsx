'use client';

import { useState } from 'react';
import { Fields, SelectField, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { AccountField, cashFlows, kinds, manuals, type Account, type Kind } from '@binas/staff-web/ledger';
import { Form } from '@binas/staff-web/parts';
import { newId } from '@binas/staff-web/new-id';

const options = <K extends string>(names: Record<K, string>) => (Object.keys(names) as K[]).map((value) => ({ value, name: names[value] }));

/** A new account of the chart, or one that is there. */
export function AccountForm({ accounts, account, done }: { accounts: Account[]; account?: Account; done?: () => void }) {
  const [id, setId] = useState(() => account?.id ?? newId());
  const { f, set, setForm } = useForm({
    code: account?.code ?? '', name: account?.name ?? '', kind: account?.kind ?? ('' as Kind | ''), header: account?.header ?? false, parent_id: account?.parent_id ?? '',
    tag: account?.tag ?? '', manual: account?.manual ?? ('both' as const), cash_flow: account?.cash_flow, description: account?.description ?? '', status: account?.status ?? ('active' as const),
  }, 'ledger.account.save');
  const saving = useSaving();
  const { at } = saving;
  const tags = [...new Set(accounts.flatMap((a) => a.tag ?? []))].sort();
  return (
    <Form right="ledger.account.save" title={account ? 'Edit the account' : 'New account'} saving={saving} fields={['name', 'code', 'kind', 'header', 'parent_id', 'tag', 'manual', 'cash_flow', 'description', 'status']} onSave={async () => {
      if (!f.kind) return saving.miss('kind');
      const body = { ...f, kind: f.kind, version: account?.version ?? 0, manual: f.header ? 'none' as const : f.manual, parent_id: f.parent_id || undefined, tag: f.tag.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/ledger/accounts/{id}', { params: { path: { id }, header }, body }))) {
        if (!account) { setId(newId()); setForm((now) => ({ ...now, code: '', name: '', description: '' })); }
        done?.();
      }
    }}>
      <Fields>
        <SelectField label="Kind" required value={f.kind} onChange={(e) => setForm((now) => ({ ...now, kind: e.target.value as Kind, parent_id: '' }))} problem={at('kind')} options={[{ value: '', name: 'Choose a kind' }, ...options(kinds)]} />
        <TextField label="Account name" required maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <TextField label="Code" required maxLength={20} value={f.code} onChange={(e) => set('code', e.target.value.toUpperCase())} problem={at('code')} />
        <SelectField label="Use" required value={f.header ? 'header' : 'detail'} onChange={(e) => set('header', e.target.value === 'header')} problem={at('header')} hint="A header only groups others"
          options={[{ value: 'detail', name: 'Detail' }, { value: 'header', name: 'Header' }]} />
        <AccountField label="Belongs to" placeholder="None" accounts={accounts.filter((a) => a.header && a.kind === f.kind && a.id !== account?.id)} value={f.parent_id} onChange={(p) => set('parent_id', p ?? '')} problem={at('parent_id')} />
        <TextField label="Tag" maxLength={40} list="account-tags" autoComplete="off" value={f.tag} onChange={(e) => set('tag', e.target.value)} hint="Accounts with one tag can be used together in a rule" problem={at('tag')} />
        <datalist id="account-tags">{tags.map((t) => <option key={t} value={t} />)}</datalist>
        {!f.header && <SelectField label="Entries by hand" required value={f.manual} onChange={(e) => set('manual', e.target.value as Account['manual'])} problem={at('manual')} options={options(manuals)} />}
        {!f.header && <SelectField label="In the cash flow" value={f.cash_flow ?? (f.kind === 'equity' ? 'financing' : 'operating')} onChange={(e) => set('cash_flow', e.target.value as Account['cash_flow'])} problem={at('cash_flow')} options={options(cashFlows)} />}
        {account && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as Account['status'])} problem={at('status')} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Disabled' }]} />}
        <TextField label="Description" wide maxLength={300} value={f.description} onChange={(e) => set('description', e.target.value)} problem={at('description')} />
      </Fields>
    </Form>
  );
}
