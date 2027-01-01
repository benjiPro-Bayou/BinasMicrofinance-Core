'use client';

import Link from 'next/link';
import { Button, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { home, named, type Bank, type Partner } from '../words';

type Line = Schemas['PartnerChoice'];
const save = 'partners.choice.save';
const services: Record<Line['service'], string> = { send: 'Send money', bill: 'Bill payment', qr: 'QR payment' };
const places: Record<Line['to'], string> = { banks: 'All banks', wallets: 'All wallets', one: 'One bank or wallet' };

/** Which partner is used for what: one list, sent as a whole. */
export function PartnerChoice() {
  const now = useLoad('partner choice', (signal) => core.GET('/partner-choices', { signal }));
  useFresh(now.again);
  const partners = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const banks = useLoad('banks', (signal) => core.GET('/banks', { signal }));
  return (
    <>
      <PageHead title="Partner choice" crumb={<Link href={home}>Partner integrations</Link>} />
      <Note>The first partner that fits and works is used. The second one is used only when the first surely did not get the payment.</Note>
      <Loaded from={now}>{(of) => <Loaded from={partners}>{({ items }) => <Loaded from={banks}>{({ items: known }) => <Lines key={of.version} of={of} partners={items} banks={known} done={now.again} />}</Loaded>}</Loaded>}</Loaded>
    </>
  );
}

function Lines({ of, partners, banks, done }: { of: Schemas['PartnerChoices']; partners: Partner[]; banks: Bank[]; done: () => void }) {
  const { f, set } = useForm({ items: of.items }, save);
  const saving = useSaving();
  const line = (n: number, next: Partial<Line>) => set('items', f.items.map((x, i) => (i === n ? { ...x, ...next } : x)));
  const choice = partners.map((p) => ({ value: p.id, name: p.name }));
  return (
    <Form right={save} saving={saving} fields={['items.']} onSave={async () => {
      const empty = f.items.findIndex((x) => !x.first);
      if (empty >= 0) return saving.miss(`items.${empty}.first`);
      const body = { version: of.version, items: f.items.map((x) => ({ ...x, above: x.above ? typed(x.above) : undefined, up_to: x.up_to ? typed(x.up_to) : undefined, bank_id: x.to === 'one' ? x.bank_id || undefined : undefined, second: x.second || undefined })) };
      if (await saving.save(body, (header) => core.PUT('/partner-choices', { params: { header }, body }))) done();
    }}>
      {f.items.map((x, n) => (
        <fieldset key={n} aria-label={`Line ${n + 1}`}>
          <Fields>
            <SelectField label={`Service, line ${n + 1}`} value={x.service} onChange={(e) => line(n, { service: e.target.value as Line['service'] })} options={named(services)} />
            <SelectField label="To" value={x.to} onChange={(e) => line(n, { to: e.target.value as Line['to'] })} options={named(places)} />
            {x.to === 'one' && <SelectField label="Bank or wallet" required value={x.bank_id ?? ''} onChange={(e) => line(n, { bank_id: e.target.value })} options={[{ value: '', name: 'Choose' }, ...banks.map((b) => ({ value: b.id, name: b.name }))]} problem={saving.at(`items.${n}.bank_id`)} />}
            <TextField label="Above" inputMode="decimal" autoComplete="off" value={x.above ?? ''} onChange={(e) => line(n, { above: e.target.value })} hint="Empty: from the smallest" />
            <TextField label="Up to" inputMode="decimal" autoComplete="off" value={x.up_to ?? ''} onChange={(e) => line(n, { up_to: e.target.value })} problem={saving.at(`items.${n}.up_to`)} hint="Empty: no end" />
            <SelectField label="First partner" required value={x.first} onChange={(e) => line(n, { first: e.target.value })} options={[{ value: '', name: 'Choose' }, ...choice]} problem={saving.at(`items.${n}.first`)} />
            <SelectField label="Second partner" value={x.second ?? ''} onChange={(e) => line(n, { second: e.target.value })} options={[{ value: '', name: 'None' }, ...choice]} problem={saving.at(`items.${n}.second`)} />
          </Fields>
          <div className="row"><Button onClick={() => set('items', f.items.filter((_, i) => i !== n))}>Remove line {n + 1}</Button></div>
        </fieldset>
      ))}
      {f.items.length === 0 && <Note>No line yet. Until there is one, no partner is chosen.</Note>}
      <div className="row"><Button onClick={() => set('items', [...f.items, { service: 'send', to: 'banks', first: '' }])}>Add a line</Button></div>
    </Form>
  );
}
