'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Details, Fields, Figures, Note, PageHead, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { DebtForm, save } from '../debt-form';
import { home, kinds, StateOf, type Debt } from '../possible-debts';

const end = 'possible.debt.end';
type What = 'change' | 'use' | 'end';
const steps: Record<Schemas['PossibleDebtStep']['what'], string> = { written: 'Written down', changed: 'Changed', used: 'Used', ended: 'Ended' };

export function OneDebt({ id }: { id: string }) {
  const debt = useLoad(id, (signal) => core.GET('/possible-debts/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={debt}>{(d) => <Whole key={d.debt.version} of={d} done={debt.again} />}</Loaded>;
}

function Whole({ of: { debt: d, steps: history }, done }: { of: Schemas['PossibleDebtFull']; done: () => void }) {
  const { makes, sees } = useRights();
  const [ask, setAsk] = useState<What | undefined>(() => (corrected(save) ? 'change' : corrected(end, '/use') ? 'use' : corrected(end) ? 'end' : undefined));
  const close = () => { setAsk(undefined); done(); };
  const open = d.state === 'open' || d.state === 'over';
  return (
    <>
      <PageHead title={`${kinds[d.kind]} ${d.number}`} crumb={<Link href={home}>Possible debts</Link>}><StateOf of={d} /></PageHead>
      {d.waits && <Note tone="wait"><SentForApproval of={d.waits} /></Note>}
      {d.state === 'over' && !d.waits && <Note tone="bad">The last day passed. It still counts until somebody says that it ended, or gives it more days.</Note>}
      <Figures items={[{ name: 'Can still become a debt', value: `${d.currency} ${amount(d.left)}` }, { name: 'Amount', value: amount(d.amount) }, { name: 'Used', value: amount(d.used) }, { name: 'Security', value: amount(d.security) }]} />
      <Card>
        <Details items={[
          ['Client', sees('clients.client.view') ? <Link href={`/back-office/clients/${d.client.id}`}>{d.client.name}</Link> : d.client.name], ['Office', d.office.name], ['Who can ask for the money', d.beneficiary],
          ['First day', fullDay(d.starts_on)], ['Last day', fullDay(d.ends_on)], ...(d.closed_on ? [['Closed on', fullDay(d.closed_on)] as [string, string]] : []),
          ['What the security is', d.security_is || 'None'], ...(d.note ? [['Note', d.note] as [string, string]] : []),
        ]} />
        {open && !d.waits && !ask && (
          <div className="row">
            {makes(end) && <Button onClick={() => setAsk('use')}>It was used</Button>}
            {makes(end) && <Button onClick={() => setAsk('end')}>It ended</Button>}
            {makes(save) && <Button onClick={() => setAsk('change')}>Change</Button>}
          </div>
        )}
      </Card>
      {open && !d.waits && ask === 'change' && <DebtForm of={d} done={close} cancel={close} />}
      {open && !d.waits && (ask === 'use' || ask === 'end') && <Closing key={ask} what={ask} of={d} close={close} />}
      <Table label="What happened" rows={history} rowKey={(s) => `${s.what} ${s.on} ${s.left} ${s.note}`} columns={[
        { name: 'What', cell: (s) => steps[s.what] },
        { name: 'Day', cell: (s) => fullDay(s.on) },
        { name: 'Amount used', right: true, cell: (s) => s.amount && amount(s.amount) },
        { name: 'Could still come', right: true, cell: (s) => amount(s.left) },
        { name: 'Last day', cell: (s) => fullDay(s.ends_on) },
        { name: 'Note', cell: (s) => s.note },
      ]} />
    </>
  );
}

function Closing({ what, of: d, close }: { what: 'use' | 'end'; of: Debt; close: () => void }) {
  const { f, set } = useForm({ amount: d.left, note: '' }, end, `/${what}`);
  const saving = useSaving(end, `/${what}`);
  const { at } = saving;
  const use = what === 'use';
  return (
    <Form right={end} title={use ? 'It was used' : 'It ended'} saving={saving} fields={['amount', 'note']} onCancel={close} onSave={async () => {
      if (!f.note.trim()) return saving.miss('note');
      const path = { id: d.id };
      const same = { version: d.version, note: f.note };
      const sum = typed(f.amount);
      if (await saving.save({ what, ...path, ...same, sum: use && sum }, (header) => (use
        ? core.POST('/possible-debts/{id}/use', { params: { path, header }, body: { ...same, amount: sum } })
        : core.POST('/possible-debts/{id}/end', { params: { path, header }, body: same })))) close();
    }}>
      <Fields>
        {use && <TextField label="Amount used" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />}
        <TextField label={use ? 'What happened' : 'Why nothing can come any more'} required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
      {use && <Note>This books nothing. The payment itself, or the loan that comes of it, is booked where it happens.</Note>}
    </Form>
  );
}
