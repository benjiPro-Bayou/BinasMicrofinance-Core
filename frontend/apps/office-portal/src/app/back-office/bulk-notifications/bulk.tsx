'use client';

import { useState } from 'react';
import { Fields, Note, PageHead, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { Automatic } from './automatic';
import { Messages } from './messages';

const places = ['', 'automatic', 'rule'];

/** Messages to many clients: written once, sent by themselves, and what they cost. */
export function Bulk({ tab }: { tab?: string }) {
  const [open, setOpen] = useState(Math.max(0, places.indexOf(tab ?? '')));
  return (
    <>
      <PageHead title="Bulk notifications" crumb="Clients" />
      <Tabs label="Bulk notifications" open={open} onOpen={setOpen} items={[{ name: 'Messages', content: <Messages /> }, { name: 'Automatic', content: <Automatic /> }, { name: 'Price and speed', content: <Rule /> }]} />
    </>
  );
}

function Rule() {
  const rule = useLoad('bulk rule', (signal) => core.GET('/bulk-rule', { signal }));
  return <Loaded from={rule}>{(r) => <RuleForm key={r.version} of={r} done={rule.again} />}</Loaded>;
}

function RuleForm({ of: r, done }: { of: Schemas['BulkRule']; done: () => void }) {
  const { f, set } = useForm({ sms_price: r.sms_price, currency: r.currency, per_minute: String(r.per_minute) }, 'bulk.rule.save');
  const saving = useSaving();
  return (
    <Form title="Price and speed" right="bulk.rule.save" saving={saving} fields={['sms_price', 'currency', 'per_minute']} onSave={async () => {
      const empty = (['sms_price', 'currency', 'per_minute'] as const).find((n) => !String(f[n]).trim());
      if (empty) return saving.miss(empty);
      const body = { version: r.version, sms_price: typed(f.sms_price), currency: f.currency.trim().toUpperCase(), per_minute: Number(f.per_minute) };
      if (await saving.save(body, (header) => core.PUT('/bulk-rule', { params: { header }, body }))) done();
    }}>
      {!r.sms_price && <Note tone="wait">Nobody has set the price yet. Until then no message to many clients can go out by SMS.</Note>}
      <Fields>
        <TextField label="Price of one part of an SMS" required inputMode="decimal" autoComplete="off" maxLength={20} value={f.sms_price} onChange={(e) => set('sms_price', e.target.value)} problem={saving.at('sms_price')} hint="From the contract with the SMS company" />
        <TextField label="Currency" required maxLength={3} autoComplete="off" value={f.currency} onChange={(e) => set('currency', e.target.value)} problem={saving.at('currency')} />
        <TextField label="Clients in a minute" required inputMode="numeric" autoComplete="off" maxLength={5} value={f.per_minute} onChange={(e) => set('per_minute', e.target.value)} problem={saving.at('per_minute')} hint="From 60 to 60,000. Codes and messages about payments always go first" />
      </Fields>
    </Form>
  );
}
