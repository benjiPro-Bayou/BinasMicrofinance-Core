'use client';

import Link from 'next/link';
import { Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { useMyDrawer } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { CurrencyField, firstOf } from '../../../shared/cash/notes';

export function TellerToTeller() {
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="Teller to teller" />
      <WithDrawer from={mine}>{(turn, m) => <Give turn={turn} mine={m} />}</WithDrawer>
    </>
  );
}

const right = 'cash.counter.give';
function Give({ turn, mine: { others, currencies, moves } }: { turn: Schemas['CashTurn']; mine: Schemas['MyDrawer'] }) {
  const { f, set } = useForm({ turn_id: '', currency: firstOf(currencies, turn.cash), amount: '', note: '' }, right);
  const saving = useSaving();
  const to = others.some((o) => o.turn_id === f.turn_id) ? f.turn_id : others[0]?.turn_id;
  return (
    <>
      {moves.length > 0 && <Note>Cash is on its way from you or to you. See <Link href="/teller/to-accept">To accept</Link>.</Note>}
      {others.length === 0 ? <Note>No other drawer is open in your office.</Note> : (
        <Form right={right} title="Give cash to another teller" saving={saving} fields={['turn_id', 'amount', 'note']} onSave={async () => {
          const body = { turn_id: to!, currency: f.currency, amount: typed(f.amount), note: f.note.trim() || undefined };
          if (!body.amount) return saving.miss('amount');
          if (await saving.save(body, (header) => core.POST('/my-drawer/give', { params: { header }, body }))) set('amount', '');
        }}>
          <Fields>
            <SelectField label="To" value={to} onChange={(e) => set('turn_id', e.target.value)} options={others.map((o) => ({ value: o.turn_id, name: `${o.name}, ${o.cashier}` }))} problem={saving.at('turn_id')} />
            <CurrencyField currencies={currencies} value={f.currency} onChange={(c) => set('currency', c)} />
            <TextField label="Amount" required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
            <TextField label="Reason" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} hint="Such as small notes" />
          </Fields>
          <p className="soft">The other teller counts the cash and accepts it. Until then it stays in your drawer, but you cannot pay it out.</p>
        </Form>
      )}
    </>
  );
}
