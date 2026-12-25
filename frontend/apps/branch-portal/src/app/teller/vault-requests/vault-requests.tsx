'use client';

import { Fields, PageHead, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { useState } from 'react';
import { pieces, tabOf, useMyDrawer, type Money, type Notes } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Moves } from '../../../shared/cash/lists';
import { CurrencyField, firstOf, Pieces } from '../../../shared/cash/notes';

const [ask, back] = ['cash.counter.ask', 'cash.counter.return'] as const;

export function VaultRequests() {
  const mine = useMyDrawer();
  const [at, setAt] = useState(() => tabOf([ask, back]));
  return (
    <>
      <PageHead title="Vault requests" />
      <Tabs label="Vault requests" open={at} onOpen={setAt} items={[
        { name: 'Ask for cash', content: <WithDrawer from={mine}>{(turn, { currencies }) => <Ask turn={turn} currencies={currencies} />}</WithDrawer> },
        { name: 'Bring cash back', content: <WithDrawer from={mine}>{(turn, { currencies }) => <Return turn={turn} currencies={currencies} />}</WithDrawer> },
        { name: 'History', content: <History /> },
      ]} />
    </>
  );
}

type Of = { turn: Schemas['CashTurn']; currencies: Money[] };

function Ask({ turn, currencies }: Of) {
  const { f, set } = useForm({ currency: firstOf(currencies, turn.cash), amount: '', note: '' }, ask);
  const saving = useSaving();
  return (
    <Form right={ask} title="Ask the vault for cash" saving={saving} fields={['amount', 'note']} onSave={async () => {
      const body = { currency: f.currency, amount: typed(f.amount), note: f.note.trim() || undefined };
      if (!body.amount) return saving.miss('amount');
      if (await saving.save(body, (header) => core.POST('/my-drawer/ask', { params: { header }, body }))) set('amount', '');
    }}>
      <Fields>
        <CurrencyField currencies={currencies} value={f.currency} onChange={(c) => set('currency', c)} />
        <TextField label="Amount" required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        <TextField label="What for" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} hint="Such as small notes" />
      </Fields>
      <p className="soft">After the approval the cash is on its way. You count it and accept it at &quot;To accept&quot;.</p>
    </Form>
  );
}

function Return({ turn, currencies }: Of) {
  const { f, set, setForm } = useForm({ currency: firstOf(currencies, turn.cash), notes: {} as Notes, note: '' }, back);
  const saving = useSaving();
  return (
    <Form right={back} title="Bring cash back to the vault" saving={saving} fields={['notes', 'note']} onSave={async () => {
      const body = { currency: f.currency, notes: pieces(f.notes), note: f.note.trim() || undefined };
      if (await saving.save(body, (header) => core.POST('/my-drawer/return', { params: { header }, body }))) set('notes', {});
    }}>
      <Fields><CurrencyField currencies={currencies} value={f.currency} onChange={(currency) => setForm((now) => ({ ...now, currency, notes: {} }))} /></Fields>
      <Pieces money={currencies.find((c) => c.code === f.currency)} notes={f.notes} onChange={(notes) => set('notes', notes)} problem={saving.at('notes')} />
      <Fields><TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} /></Fields>
      <p className="soft">Whoever approves counts the cash and takes it into the vault.</p>
    </Form>
  );
}

function History() {
  const pages = usePages('my-moves');
  const list = useLoad(`my-moves ${pages.cursor}`, (signal) => core.GET('/my-drawer/moves', { params: { query: { cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return <Moves label="My cash movements" from={list} pages={pages} />;
}
