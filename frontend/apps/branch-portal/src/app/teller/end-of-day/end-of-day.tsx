'use client';

import Link from 'next/link';
import { Note, PageHead } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { useMyDrawer, type Counted, type Money } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { countFields, Counts, countsFor } from '../../../shared/cash/notes';

export function EndOfDay() {
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="End of day" />
      <WithDrawer from={mine}>{(turn, { currencies, moves }) => moves.length > 0
        ? <Note tone="wait">Cash is still on its way from you or to you. <Link href="/teller/to-accept">Accept or refuse it first</Link>.</Note>
        : <Close turn={turn} currencies={currencies} />}</WithDrawer>
    </>
  );
}

const right = 'cash.counter.close';
function Close({ turn, currencies }: { turn: Schemas['CashTurn']; currencies: Money[] }) {
  const { f, set } = useForm({ counts: [] as Counted[] }, right);
  const saving = useSaving();
  return (
    <Form right={right} title={`Close ${turn.drawer.name}`} saving={saving} fields={countFields(turn.cash.length)} onSave={async () => {
      const body = { turn_id: turn.id, counts: countsFor(turn.cash, f.counts) };
      await saving.save(body, (header) => core.POST('/my-drawer/close', { params: { header }, body }));
    }}>
      <p>Count all cash. It goes back to the vault, and the drawer is empty over night.</p>
      {turn.cash.length === 0 && <Note>There was no cash in this drawer today.</Note>}
      <Counts should={turn.cash} currencies={currencies} counts={f.counts} onChange={(counts) => set('counts', counts)} at={saving.at} />
      <p className="soft">The person who takes the cash into the vault counts it again and approves. Then your drawer is closed. If you serve somebody before that, you must count again.</p>
    </Form>
  );
}
