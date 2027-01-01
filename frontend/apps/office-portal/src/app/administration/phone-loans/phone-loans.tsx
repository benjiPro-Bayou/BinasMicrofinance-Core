'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, FindField, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { textOf } from '@binas/staff-web/menus/form-fields';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import { TextsField } from '../../../shared/menus/texts';
import { named } from '../integrations/words';

type Offer = Schemas['PhoneLoanOffer'];
const [save, stop] = ['phoneloans.offer.save', 'phoneloans.offer.stop'];
const kinds: Record<Offer['kind'], string> = { cash: 'Money into an account', pay_later: 'Pay a bill or an order later', advance: 'Advance, paid back with a share of the sales' };

/** Loans that clients take on the phone. Staff agree to the rules, and the program decides each loan by them. */
export function PhoneLoans() {
  const { makes } = useRights();
  const list = useLoad('phone loans', (signal) => core.GET('/phone-loans', { signal }));
  const [chosen, setChosen] = useState<string | undefined>(() => corrected(save) && keyAfter(corrected(save)!.address, 'phone-loans'));
  const [off, setOff] = useState<Offer>();
  const close = () => { setChosen(undefined); setOff(undefined); };
  const done = () => { close(); list.again(); };
  const of = list.data?.items.find((a) => a.id === chosen);
  return (
    <>
      <PageHead title="Loans on the phone" crumb="Products">{makes(save) && !chosen && !off && <Button look="main" onClick={() => setChosen('new')}>Add a loan</Button>}</PageHead>
      <Note>A client takes such a loan in the client app, and the money comes at once. Nobody decides the single loan. Two persons agree to the rules here, and every loan is checked like all others.</Note>
      {chosen && list.data && <OfferForm key={chosen} id={chosen} of={of} done={done} cancel={close} />}
      {off && <Stop key={off.id} of={off} done={done} cancel={close} />}
      <Table label="Loans on the phone" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No loan on the phone yet. Clients do not see the page for them before there is one." columns={[
        { name: 'Loan', cell: (a) => <>{textOf(a.names)}<small> {kinds[a.kind]}</small></> },
        { name: 'Product', cell: (a) => a.product },
        { name: 'First loan, and the most', right: true, cell: (a) => `${a.currency} ${amount(a.first)}, ${amount(a.most)}` },
        { name: 'Given', right: true, cell: (a) => a.given }, { name: 'Running', right: true, cell: (a) => a.running },
        { name: 'Owed', right: true, cell: (a) => amount(a.owed) }, { name: 'Late', right: true, cell: (a) => (a.late ? <Chip tone="bad">{a.late}</Chip> : 0) },
        { name: 'Status', cell: (a) => <>{a.active ? <Chip tone="good">In the client app</Chip> : <Chip tone="off">Off</Chip>}{a.stopped_why && <small> {a.stopped_why}</small>}{a.waits && <small> Request {a.waits.number} waits</small>}</> },
        ...(makes(save) || makes(stop) ? [{ name: '', cell: (a: Offer) => (
          <span className="row">
            {makes(save) && <Button aria-label={`Change ${textOf(a.names)}`} onClick={() => { setOff(undefined); setChosen(a.id); }}>Change</Button>}
            {makes(stop) && a.active && <Button aria-label={`Stop ${textOf(a.names)}`} onClick={() => { setChosen(undefined); setOff(a); }}>Stop</Button>}
          </span>
        ) }] : []),
      ]} />
    </>
  );
}

const sums = ['least', 'first', 'most'] as const;
const numbers = ['step', 'income_percent', 'months', 'days_least', 'position'] as const;

function OfferForm({ id: chosen, of: a, done, cancel }: { id: string; of?: Offer; done: () => void; cancel: () => void }) {
  const [id] = useState(() => (chosen === 'new' ? newId() : chosen));
  const { f, set, setForm } = useForm({
    names: a?.names ?? {} as Offer['names'], texts: a?.texts ?? {} as Offer['texts'], kind: a?.kind ?? 'cash' as Offer['kind'], product_id: a?.product_id ?? '', officer_id: a?.officer_id ?? '',
    least: a?.least ?? '', first: a?.first ?? '', most: a?.most ?? '', step: String(a?.step ?? 20), counts: a?.counts.join(', ') ?? '', income_percent: String(a?.income_percent ?? 30), months: String(a?.months ?? 3), days_least: String(a?.days_least ?? 90),
    level_least: String(a?.level_least ?? 2), share: a?.share ? String(a.share) : '', position: String(a?.position ?? 1), active: a?.active ?? true,
  }, save);
  const [officer, setOfficer] = useState(a && { id: a.officer_id, name: a.officer });
  const products = useLoad('loan products', (signal) => core.GET('/products/{kind}', { params: { path: { kind: 'loan' } }, signal }));
  const menu = useLoad('menu client-app', (signal) => core.GET('/menus/{menu}', { params: { path: { menu: 'client-app' } }, signal }));
  const languages = menu.data?.languages ?? [];
  const saving = useSaving();
  const { at } = saving;
  const text = (name: typeof sums[number] | typeof numbers[number] | 'share', label: string, hint?: string) => (
    <TextField label={label} required inputMode={(sums as readonly string[]).includes(name) ? 'decimal' : 'numeric'} autoComplete="off" maxLength={20} value={f[name]} onChange={(e) => set(name, e.target.value)} problem={at(name)} hint={hint} />
  );
  return (
    <Form right={save} title={a ? textOf(a.names) : 'Add a loan on the phone'} saving={saving} onCancel={cancel} fields={['names', 'texts', 'product_id', 'officer_id', ...sums, ...numbers, 'counts', 'share']} onSave={async () => {
      const main = languages[0]?.language ?? 'en';
      const empty = !f.names[main]?.trim() ? 'names' as const : (['product_id', 'officer_id', ...sums, ...numbers] as const).find((n) => !f[n].trim()) ?? (f.kind === 'advance' && !f.share.trim() ? 'share' as const : undefined);
      if (empty) return saving.miss(empty);
      const counts = f.counts.split(/[\s,]+/).filter(Boolean).map(Number);
      const body = {
        version: a?.version ?? 0, names: f.names, texts: f.texts, kind: f.kind, product_id: f.product_id, officer_id: f.officer_id, least: typed(f.least), first: typed(f.first), most: typed(f.most), counts, level_least: Number(f.level_least), active: f.active,
        step: Number(f.step), income_percent: Number(f.income_percent), months: Number(f.months), days_least: Number(f.days_least), position: Number(f.position), ...(f.kind === 'advance' ? { share: Number(f.share) } : {}),
      };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/phone-loans/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <TextsField label="Name" required most={30} languages={languages} value={f.names} onChange={(x) => set('names', x)} problem={at('names')} />
      <TextsField label="What it is for" most={200} languages={languages} value={f.texts} onChange={(x) => set('texts', x)} problem={at('texts')} />
      <Fields>
        <SelectField label="What the client gets" value={f.kind} onChange={(e) => setForm({ ...f, kind: e.target.value as Offer['kind'], share: '' })} options={named(kinds)} />
        <SelectField label="Loan product" required value={f.product_id} onChange={(e) => set('product_id', e.target.value)} problem={at('product_id')} hint="Interest, fees, time and accounts come from there" options={[{ value: '', name: 'Choose' }, ...(products.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} />
        <FindField label="Who looks after these loans" required value={officer} onChange={(x) => { setOfficer(x); set('officer_id', x?.id ?? ''); }} find={findStaff} problem={at('officer_id')} hint="A loan officer of the head office" />
      </Fields>
      <Fields>
        {text('least', 'The smallest loan')}
        {text('first', 'The most for a first loan')}
        {text('step', 'Percent more after each loan that was paid well')}
        {text('most', 'The most for anybody')}
        {text('income_percent', 'At most this percent of the money of a month', 'What others paid into the accounts of the client')}
        {text('months', 'Months to look back')}
      </Fields>
      <Fields>
        {text('days_least', 'Days somebody must be a client')}
        <SelectField label="Level of the client at least" value={f.level_least} onChange={(e) => set('level_least', e.target.value)} options={['1', '2', '3'].map((n) => ({ value: n, name: `Level ${n}` }))} />
        <TextField label="Numbers of payments to choose from" autoComplete="off" maxLength={30} value={f.counts} onChange={(e) => set('counts', e.target.value)} problem={at('counts')} hint="Such as 1, 2, 3. Empty: as the product says" />
        {f.kind === 'advance' && text('share', 'Percent of each day’s sales that pays it back')}
        {text('position', 'Place in the list')}
      </Fields>
      <CheckField label="In the client app" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
      <p className="soft">Loans that were given keep what the client agreed to. A phone that is new gets no loan, and neither does anybody with a late one.</p>
    </Form>
  );
}

function Stop({ of: a, done, cancel }: { of: Offer; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form title={`Stop ${textOf(a.names)}`} right={stop} atOnce action="Stop it now" saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      if (await saving.save(f, (header) => core.POST('/phone-loans/{id}/stop', { params: { path: { id: a.id }, header }, body: f }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>Nobody gets a new loan of this kind from now on. Loans that were given go on as agreed. A second person looks at it afterwards, and beginning again needs an approval.</Note>
    </Form>
  );
}
