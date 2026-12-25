'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Fields, Note, PageHead, SelectField, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useFresh, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { pieces, tabOf, useOffice, type Counted, type Notes } from '../../../shared/cash/data';
import { Moves, OfficeTools } from '../../../shared/cash/lists';
import { Count, countFields, Counts, countsFor, CurrencyField, firstOf, Pieces } from '../../../shared/cash/notes';
import { useVault, VaultNow } from '../../../shared/cash/vault-now';

type Vault = Schemas['CashVault'];
const [bank, count, closeDay] = ['cash.vault.bank', 'cash.vault.count', 'cash.vault.close_day'] as const;

export function VaultPage() {
  const { office, choose } = useOffice();
  const vault = useVault(office?.id);
  const [at, setAt] = useState(() => tabOf(['', bank, count, closeDay]));
  return (
    <>
      <PageHead title="Vault" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      <Loaded from={vault}>{(v) => (
        <Tabs label="Vault" open={v.day_closed ? 0 : at} onOpen={setAt} items={[
          { name: 'Now', content: <><VaultNow vault={v} />{v.waits && <Note tone="wait">A count of this vault waits for approval, <Link href={`/supervisor/to-check/${v.waits.request_id}`}>request {v.waits.number}</Link>.</Note>}<h2>Cash that was moved</h2><History key={v.office.id} office={v.office.id} /></> },
          ...(v.day_closed ? [] : [
            { name: 'With the bank', content: <Bank key={v.office.id} vault={v} /> },
            { name: 'Count the vault', content: <CountOne key={v.office.id} vault={v} /> },
            { name: 'Close the day', content: <CloseDay key={v.office.id} vault={v} /> },
          ]),
        ]} />
      )}</Loaded>
    </>
  );
}

function History({ office }: { office: string }) {
  const pages = usePages(office);
  const list = useLoad(`${office} ${pages.cursor}`, (signal) => core.GET('/offices/{id}/cash-moves', { params: { path: { id: office }, query: { cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return <Moves label="Cash that was moved" from={list} pages={pages} />;
}

function Bank({ vault: { office, banks, cash, currencies } }: { vault: Vault }) {
  const { f, set, setForm } = useForm({ direction: 'from_bank' as Schemas['CashBankWay'], account_id: banks[0]?.id ?? '', currency: firstOf(currencies, cash), notes: {} as Notes, slip: '', note: '' }, bank);
  const saving = useSaving();
  if (banks.length === 0) return <Note tone="wait">The chart of accounts has no account with the tag Bank yet. An accountant can add it.</Note>;
  return (
    <Form right={bank} title="Move cash between the vault and the bank" saving={saving} fields={['account_id', 'notes', 'slip', 'note']} onSave={async () => {
      const body = { ...f, notes: pieces(f.notes), slip: f.slip.trim() || undefined, note: f.note.trim() || undefined };
      if (await saving.save({ office: office.id, ...body }, (header) => core.POST('/offices/{id}/vault/bank', { params: { path: { id: office.id }, header }, body }))) set('notes', {});
    }}>
      <Fields>
        <SelectField label="Direction" value={f.direction} onChange={(e) => set('direction', e.target.value as 'to_bank')} options={[{ value: 'from_bank', name: 'From the bank to the vault' }, { value: 'to_bank', name: 'From the vault to the bank' }]} />
        <SelectField label="Account of the bank" value={f.account_id} onChange={(e) => set('account_id', e.target.value)} options={banks.map((b) => ({ value: b.id, name: b.name }))} problem={saving.at('account_id')} />
        <TextField label="Slip number" maxLength={60} value={f.slip} onChange={(e) => set('slip', e.target.value)} problem={saving.at('slip')} />
        <CurrencyField currencies={currencies} value={f.currency} onChange={(currency) => setForm((now) => ({ ...now, currency, notes: {} }))} />
      </Fields>
      <Pieces money={currencies.find((c) => c.code === f.currency)} notes={f.notes} onChange={(notes) => set('notes', notes)} problem={saving.at('notes')} />
      <Fields><TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} /></Fields>
    </Form>
  );
}

function CountOne({ vault: { office, cash, currencies } }: { vault: Vault }) {
  const { f, setForm } = useForm({ currency: firstOf(currencies, cash), notes: {} as Notes, reason: '' }, count);
  const saving = useSaving();
  const should = { currency: f.currency, amount: cash.find((c) => c.currency === f.currency)?.amount ?? '0' };
  return (
    <Form right={count} title="Count the vault" saving={saving} fields={['notes', 'expected', 'reason']} onSave={async () => {
      const body = countsFor([should], [{ ...f, expected: should.amount }])[0]!;
      await saving.save({ office: office.id, ...body }, (header) => core.POST('/offices/{id}/vault/count', { params: { path: { id: office.id }, header }, body }));
    }}>
      <Fields><CurrencyField currencies={currencies} value={f.currency} onChange={(currency) => setForm({ currency, notes: {}, reason: '' })} /></Fields>
      <Count of={should} money={currencies.find((c) => c.code === f.currency)} count={{ ...f, expected: should.amount }} onChange={(c) => setForm({ currency: c.currency, notes: c.notes, reason: c.reason ?? '' })} at={saving.at} />
      <p className="soft">What is missing or too much is booked after the approval.</p>
    </Form>
  );
}

function CloseDay({ vault: { office, cash, currencies, open_drawers } }: { vault: Vault }) {
  const { f, set } = useForm({ counts: [] as Counted[] }, closeDay);
  const saving = useSaving();
  const should = cash.filter((c) => /[1-9]/.test(c.amount));
  if (open_drawers > 0) return <Note tone="wait">{open_drawers === 1 ? '1 drawer is' : `${open_drawers} drawers are`} still open. Close them first, see <Link href="/supervisor/tellers">Tellers</Link>.</Note>;
  return (
    <Form right={closeDay} title={`Close the day of ${office.name}`} saving={saving} fields={countFields(should.length)} onSave={async () => {
      const body = { counts: countsFor(should, f.counts) };
      await saving.save({ office: office.id, ...body }, (header) => core.POST('/offices/{id}/vault/close-day', { params: { path: { id: office.id }, header }, body }));
    }}>
      <p>Count the vault. After the approval no cash moves in this office until the next business day.</p>
      {should.length === 0 && <Note>The vault is empty.</Note>}
      <Counts should={should} currencies={currencies} counts={f.counts} onChange={(counts) => set('counts', counts)} at={saving.at} />
    </Form>
  );
}
