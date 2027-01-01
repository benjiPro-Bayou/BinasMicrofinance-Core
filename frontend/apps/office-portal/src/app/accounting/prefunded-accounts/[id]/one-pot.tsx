'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Note, PageHead, Table, TextField, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { PaymentList } from '@binas/staff-web/outside/list';

const right = 'payments.load.make';
type Pot = Schemas['PartnerPot'];
const kinds: Record<Pot['kind'], string> = { with_partner: 'Loaded with the partner', with_us: 'Loaded here by the partner', open: 'Not settled yet' };
const levels: Record<Pot['level'], [string, Tone]> = { good: ['Enough', 'good'], warn: ['Low', 'wait'], load: ['Load money now', 'bad'], stop: ['No more payments', 'bad'] };

const useMoney = (id: string) => {
  const money = useLoad(`partner money ${id}`, (signal) => core.GET('/partners/{id}/money', { params: { path: { id } }, signal }));
  useFresh(money.again);
  return money;
};

export function Levels({ id }: { id: string }) {
  const money = useMoney(id);
  return <Loaded from={money}>{({ pots }) => <>{pots.map((p) => <span key={p.kind + p.currency} className="whole"><span className="num">{sum(p.currency, p.free)}</span> {p.kind === 'with_partner' && <Chip tone={levels[p.level][1]}>{levels[p.level][0]}</Chip>} </span>)}</>}</Loaded>;
}

export function OnePot({ id }: { id: string }) {
  const { makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(right));
  const partner = useLoad(`partner ${id} `, (signal) => core.GET('/partners/{id}', { params: { path: { id } }, signal }));
  const money = useMoney(id);
  return (
    <Loaded from={partner}>{({ partner: p }) => (
      <>
        <PageHead title={p.name} crumb={<Link href="/accounting/prefunded-accounts">Prefunded accounts</Link>}>
          {makes(right) && p.out === 'with_partner' && !open && <Button look="main" onClick={() => setOpen(true)}>Load money</Button>}
        </PageHead>
        <Loaded from={money}>{({ pots, loads, waits }) => (
          <>
            {waits && !open && <Note tone="wait"><SentForApproval of={waits} /></Note>}
            {open && <Load id={id} currency={p.currency ?? ''} done={() => { setOpen(false); money.again(); }} close={() => setOpen(false)} />}
            <div className="home">
              {pots.map((x) => (
                <Card key={x.kind + x.currency} title={kinds[x.kind]} right={x.kind === 'with_partner' && <Chip tone={levels[x.level][1]}>{levels[x.level][0]}</Chip>}>
                  <p className="figure"><strong className="num">{sum(x.currency, x.free)}</strong></p>
                  <Details items={[['Balance', sum(x.currency, x.balance)], ['For payments on their way', sum(x.currency, x.reserved)], [x.kind === 'open' ? 'Together' : 'Free', sum(x.currency, x.free)]]} />
                </Card>
              ))}
            </div>
            <Table label="Loads" rows={loads} rowKey={(l) => l.id} empty="No money was loaded yet." columns={[
              { name: 'Time', cell: (l) => <span className="whole">{fullTime(l.at)}</span> },
              { name: 'Transfer at our bank', cell: (l) => <span className="num">{l.reference}</span> },
              { name: 'Note', cell: (l) => l.note ?? '' },
              { name: 'By', cell: (l) => l.by },
              { name: 'Amount', right: true, cell: (l) => <span className="num">{l.amount.replace(/[\d.]+$/, amount)}</span> },
            ]} />
          </>
        )}</Loaded>
        <h2>Payments</h2>
        <PaymentList partner={id} page={(payment) => `/accounting/partner-payments/${payment}`} />
      </>
    )}</Loaded>
  );
}

function Load({ id, currency, done, close }: { id: string; currency: string; done: () => void; close: () => void }) {
  const { f, set } = useForm({ amount: '', reference: '', note: '' }, right, id);
  const saving = useSaving(right, id);
  return (
    <Form title="Load money" right={right} saving={saving} fields={['amount', 'reference', 'note']} onCancel={close} onSave={async () => {
      const body = { amount: typed(f.amount), reference: f.reference.trim(), note: f.note.trim() || undefined };
      if (!body.amount) return saving.miss('amount');
      if (!body.reference) return saving.miss('reference');
      if (await saving.save(body, (header) => core.POST('/partners/{id}/loads', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        <TextField label="Number of the transfer at our bank" required maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={saving.at('reference')} hint="One transfer is written down once" />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <Note>First send the money from our bank account, then write it down here. This page sends nothing to the bank.</Note>
    </Form>
  );
}
