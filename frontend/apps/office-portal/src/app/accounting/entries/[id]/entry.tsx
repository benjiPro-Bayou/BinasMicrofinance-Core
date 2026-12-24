'use client';

import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import { Button, Card, Chip, Details, Fields, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { money, sides } from '../../../../shared/amounts';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { accountName, cameFrom, entryKinds, kinds, paymentFields } from '../../../../shared/ledger';
import { useRights } from '../../../../shared/me';
import { Form, fullDay, fullTime, Loaded } from '../../../../shared/parts';

type Full = Schemas['LedgerEntry'];

export function Entry({ id }: { id: string }) {
  const { makes } = useRights();
  const [ask, setAsk] = useState(false);
  const entry = useLoad(id, (signal) => core.GET('/ledger/entries/{id}', { params: { path: { id } }, signal }));
  const types = useLoad('payment types', (signal) => core.GET('/payment-types', { signal }));
  return (
    <Loaded from={entry}>{(e) => (
      <>
        <PageHead title={`Entry ${e.number}`} crumb={<Link href="/accounting/entries">Journal entries</Link>}>
          {e.may_reverse && makes('ledger.entry.reverse') && <Button onClick={() => setAsk(true)}>Ask to reverse</Button>}
        </PageHead>
        <Card title="Entry" right={<Chip tone={e.reversed_by ? 'bad' : entryKinds[e.kind][1]}>{e.reversed_by ? 'Reversed' : entryKinds[e.kind][0]}</Chip>}>
          <Details items={[
            ['Date', fullDay(e.date)], ['Office', e.office.name], ['By', e.by], ['Booked', fullTime(e.booked_at)], ['Came from', cameFrom(e.source)],
            ...some('Accounting rule', e.rule?.name), ...some('Reference number', e.reference), ...some('Comment', e.comment),
            ...some('Reversed by', e.reversed_by && <Link href={`/accounting/entries/${e.reversed_by.id}`}>Entry {e.reversed_by.number}</Link>),
            ...some('Reverses', e.reverses && <Link href={`/accounting/entries/${e.reverses.id}`}>Entry {e.reverses.number}</Link>),
            ...some('Payment type', e.payment && (types.data?.items.find((t) => t.id === e.payment?.payment_type_id)?.name ?? 'Unknown')),
            ...paymentFields.flatMap(([key, name]) => some(name, e.payment?.[key])),
          ]} />
        </Card>
        {ask && <Reverse entry={e} done={() => { setAsk(false); entry.again(); }} cancel={() => setAsk(false)} />}
        <Table label="Lines" rows={e.lines} rowKey={(l) => String(l.number)} total={['Total', '', '', total(e, 'debit'), total(e, 'credit')]} columns={[
          { name: 'Account', cell: (l) => <Link href={`/accounting/chart-of-accounts/${l.account.id}`}>{accountName(l.account)}</Link> },
          { name: 'Kind', cell: (l) => kinds[l.account.kind] },
          { name: 'Office', cell: (l) => l.office.name },
          { name: 'Debit', right: true, cell: (l) => l.side === 'debit' && money(l) },
          { name: 'Credit', right: true, cell: (l) => l.side === 'credit' && money(l) },
        ]} />
      </>
    )}</Loaded>
  );
}

const some = (name: string, value?: ReactNode): [string, ReactNode][] => value ? [[name, value]] : [];

/** Each currency on its own. */
function total(e: Full, side: 'debit' | 'credit') {
  const currencies = [...new Set(e.lines.map((l) => l.currency))];
  return currencies.map((c) => {
    const list = e.lines.filter((l) => l.currency === c && l.side === side).map((l) => l.amount);
    return `${c} ${sides(list, [], list[0]?.split('.')[1]?.length ?? 0).debit}`;
  }).join(', ');
}

function Reverse({ entry, done, cancel }: { entry: Full; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ comment: '' }, 'ledger.entry.reverse');
  const saving = useSaving();
  return (
    <Form right="ledger.entry.reverse" title={`Reverse entry ${entry.number}`} saving={saving} fields={['comment']} onCancel={cancel} onSave={async () => {
      if (await saving.save({ id: entry.id, ...f }, (header) => core.POST('/ledger/entries/{id}/reverse', { params: { path: { id: entry.id }, header }, body: f }))) done();
    }}>
      <p>A new entry books the same amounts the other way round, on the business date of today. The old one stays as it is.</p>
      <Fields><TextField label="Why" required maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={saving.at('comment')} /></Fields>
    </Form>
  );
}
