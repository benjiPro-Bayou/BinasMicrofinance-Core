'use client';

import { useState } from 'react';
import { Card, Details, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, minus, worth } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { pieces, useMyDrawer, type Notes } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { CurrencyField, firstOf, Pieces } from '../../../shared/cash/notes';

export function CashCount() {
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="Cash count" />
      <WithDrawer from={mine}>{(turn, { currencies }) => <Count key={turn.id} turn={turn} currencies={currencies} />}</WithDrawer>
    </>
  );
}

const right = 'cash.counter.count';
function Count({ turn, currencies }: { turn: Schemas['CashTurn']; currencies: Schemas['CashMoney'][] }) {
  const { f, set, setForm } = useForm({ currency: firstOf(currencies, turn.cash), notes: {} as Notes, note: '' });
  const [last, setLast] = useState<Schemas['CashCounted']>();
  const saving = useSaving();
  const money = currencies.find((c) => c.code === f.currency);
  const there = turn.cash.find((c) => c.currency === f.currency)?.amount ?? '0';
  const difference = minus(worth(f.notes, money?.decimals), there, money?.decimals);
  return (
    <div className="home">
      <Form right={right} atOnce action="Save count" title="Notes and coins" saving={saving} fields={['notes', 'note']} onSave={async () => {
        const body = { currency: f.currency, notes: pieces(f.notes), note: f.note.trim() || undefined };
        let got: Schemas['CashCounted'] | undefined;
        if (await saving.save(body, async (header) => { const a = await core.POST('/my-drawer/count', { params: { header }, body }); got = a.data; return a; })) setLast(got);
      }}>
        <Fields><CurrencyField currencies={currencies} value={f.currency} onChange={(currency) => { setForm((now) => ({ ...now, currency, notes: {} })); setLast(undefined); }} /></Fields>
        <Pieces money={money} notes={f.notes} onChange={(notes) => set('notes', notes)} problem={saving.at('notes')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Form>
      <div className="stack">
        <Card title="Compare">
          <Details items={[['Should be there', amount(there)], ['Counted', worth(f.notes, money?.decimals)], ['Difference', difference]]} />
          {last && saving.saved && (isNothing(last.difference) ? <Note tone="good">The count is saved, and it is right.</Note> : <Note tone="wait">The count is saved with a difference of {amount(last.difference)}. Nothing was booked.</Note>)}
        </Card>
        <Note>A count books nothing. A difference is booked only when you close the drawer at the end of the day.</Note>
      </div>
    </div>
  );
}
