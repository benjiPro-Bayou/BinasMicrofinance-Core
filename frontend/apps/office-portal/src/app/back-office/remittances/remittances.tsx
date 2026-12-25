'use client';

import { useState } from 'react';
import { Details, Fields, Note, PageHead, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { RemittanceList } from '@binas/staff-web/remittances/list';

const right = 'remittances.rule.save';

/** Money that clients send by name from one branch to another. */
export function Remittances() {
  const { sees } = useRights();
  const [at, setAt] = useState<number>();
  const items = [
    ...(sees('remittances.remittance.view') ? [{ name: 'Remittances', content: <RemittanceList page={(id) => `/back-office/remittances/${id}`} first="ready" which={['ready', 'held', 'paid', 'returned', 'all']} /> }] : []),
    ...(sees('remittances.rule.view') ? [{ name: 'Amounts and fee', content: <Rules /> }] : []),
  ];
  return (
    <>
      <PageHead title="Remittances" crumb="Payments" />
      <Tabs label="Remittances" open={at ?? (corrected(right) ? items.length - 1 : 0)} onOpen={setAt} items={items} />
    </>
  );
}

function Rules() {
  const rules = useLoad('remittance rules', (signal) => core.GET('/remittance-rules', { signal }));
  return (
    <Loaded from={rules}>{(r) => (
      <>
        {r.version === 0 ? <Note tone="wait">Nobody has set the amounts yet, so branches cannot send money by name.</Note> : (
          <Details items={[['Fee', `${sum(r.currency, r.fee)} and ${r.percent}%`], ['Most for one', sum(r.currency, r.most)], ['Most in a day', sum(r.currency, r.most_day)], ['Days to fetch it', String(r.days)], ['Reason', r.reason]]} />
        )}
        {r.waits ? <Note tone="wait"><SentForApproval of={r.waits} /></Note> : <Edit key={r.version} rules={r} done={rules.again} />}
      </>
    )}</Loaded>
  );
}

function Edit({ rules: r, done }: { rules: Schemas['RemittanceRules']; done: () => void }) {
  const first = r.version ? r : { most: '', most_day: '', fee: '', percent: '', days: 30 };
  const { f, set } = useForm({ most: first.most, most_day: first.most_day, fee: first.fee, percent: first.percent, days: String(first.days), reason: '' }, right);
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form title="Change them" right={right} saving={saving} fields={['most', 'most_day', 'fee', 'percent', 'days', 'reason']} onSave={async () => {
      const body = { version: r.version, most: typed(f.most), most_day: typed(f.most_day), fee: typed(f.fee), percent: typed(f.percent), days: Number(f.days), reason: f.reason.trim() };
      if (await saving.save(body, (header) => core.PUT('/remittance-rules', { params: { header }, body }))) done();
    }}>
      <Fields>
        <TextField label={`Most for one, in ${r.currency}`} required inputMode="decimal" value={f.most} onChange={(e) => set('most', e.target.value)} problem={at('most')} />
        <TextField label={`Most in a day, in ${r.currency}`} required inputMode="decimal" value={f.most_day} onChange={(e) => set('most_day', e.target.value)} problem={at('most_day')} hint="What one client can send" />
        <TextField label={`Fixed fee, in ${r.currency}`} required inputMode="decimal" value={f.fee} onChange={(e) => set('fee', e.target.value)} problem={at('fee')} />
        <TextField label="Fee in percent" required inputMode="decimal" value={f.percent} onChange={(e) => set('percent', e.target.value)} problem={at('percent')} hint="Of the amount, added to the fixed fee" />
        <TextField label="Days to fetch it" required inputMode="numeric" value={f.days} onChange={(e) => set('days', e.target.value)} problem={at('days')} hint="Afterwards only the sender gets it" />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
      </Fields>
    </Form>
  );
}
