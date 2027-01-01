'use client';

import { useState } from 'react';
import { Button, Card, CheckField, Chip, Fields, Figures, Note, PageHead, Pills, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, useChart } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';

type Sums = Schemas['WalletSums'];
const [save, move] = ['wallets.cover.save', 'wallets.cover.move'];

/** All mobile wallets together, and the money that the institution holds for them. */
export function Wallets() {
  const list = useLoad('wallets', (signal) => core.GET('/wallets', { signal }));
  return (
    <>
      <PageHead title="Mobile wallets" crumb="Partners" />
      <Note>The money in the wallets belongs to the clients. The institution keeps the same amount on an account that is for nothing else, and the night compares the two.</Note>
      <Loaded from={list}>{({ items }) => (items.length
        ? <>{items.map((s) => <OneCurrency key={`${s.currency} ${s.total} ${s.held} ${s.cover?.version}`} of={s} again={list.again} />)}</>
        : <Note>There is no wallet yet. Make an account type that is a mobile wallet, and a savings product with it. Clients open it in the client app.</Note>)}</Loaded>
    </>
  );
}

const wordsOf = (missing?: string) => (!missing ? 'Nobody said yet where it is' : isNothing(missing) ? 'The same as in the wallets' : missing.startsWith('-') ? `${amount(missing.slice(1))} more than needed` : `${amount(missing)} is missing`);

function OneCurrency({ of: s, again }: { of: Sums; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState<'cover' | 'move' | undefined>(() => (['cover', 'move'] as const).find((x) => keyAfter(corrected(x === 'cover' ? save : move)?.address, 'wallets') === s.currency));
  const days = useLoad(`wallet days ${s.currency}`, (signal) => core.GET('/wallets/days', { params: { query: { currency: s.currency } }, signal }));
  const close = () => setOpen(undefined);
  const done = () => { close(); again(); };
  return (
    <Card title={`Wallets in ${s.currency}`}>
      <Figures items={[
        { name: 'In all wallets', value: amount(s.total), note: `${s.wallets} open, ${s.products.map((p) => p.name).join(', ')}` },
        { name: 'Held for them', value: s.held ? amount(s.held) : 'Not known', note: wordsOf(s.missing), ...(s.missing && !isNothing(s.missing) && !s.missing.startsWith('-') ? { tone: 'bad' as const } : {}) },
      ]} />
      {s.mixed.map((name) => <Note key={name} tone="bad">The product {name} is no wallet and uses the same ledger account, so the total is not right. Give the wallets their own account.</Note>)}
      {s.cover && <p>The money is on {s.cover.held.name}. It comes from {s.cover.own.name}. {s.cover.automatic ? 'The night books the difference by itself.' : 'Staff book what the bank moved.'}</p>}
      {s.waits && <p className="soft">Request {s.waits.number} waits for a second person.</p>}
      {!open && (
        <div className="row">
          {makes(move) && s.cover && <Button look="main" onClick={() => setOpen('move')}>Book a transfer</Button>}
          {makes(save) && <Button look={s.cover ? undefined : 'main'} onClick={() => setOpen('cover')}>{s.cover ? 'Change the accounts' : 'Say where the money is'}</Button>}
        </div>
      )}
      {open === 'cover' && <Cover of={s} done={done} cancel={close} />}
      {open === 'move' && <Move of={s} done={done} cancel={close} />}
      <Table label={`The last days of the wallets in ${s.currency}`} rows={days.data?.items} rowKey={(d) => d.day} problem={days.problem?.text} empty="No day ended since there are wallets." columns={[
        { name: 'Day', cell: (d) => d.day }, { name: 'Wallets', right: true, cell: (d) => d.wallets }, { name: 'In the wallets', right: true, cell: (d) => amount(d.total) },
        { name: 'Held for them', right: true, cell: (d) => (d.held ? amount(d.held) : '') }, { name: 'Booked by the night', right: true, cell: (d) => (d.moved ? amount(d.moved) : '') },
        { name: 'Result', cell: (d) => (!d.missing ? <Chip tone="wait">Nothing to compare</Chip> : isNothing(d.missing) ? <Chip tone="good">The same</Chip> : <Chip tone={d.missing.startsWith('-') ? 'wait' : 'bad'}>{wordsOf(d.missing)}</Chip>) },
      ]} />
    </Card>
  );
}

function Cover({ of: s, done, cancel }: { of: Sums; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ held_id: s.cover?.held.id ?? '', own_id: s.cover?.own.id ?? '', automatic: s.cover?.automatic ?? false }, save, `/wallets/${s.currency}/`);
  const chart = useChart();
  const saving = useSaving();
  return (
    <Form right={save} title={`Where the money for the wallets in ${s.currency} is`} saving={saving} onCancel={cancel} fields={['held_id', 'own_id']} onSave={async () => {
      const empty = (['held_id', 'own_id'] as const).find((n) => !f[n]);
      if (empty) return saving.miss(empty);
      const body = { ...f, version: s.cover?.version ?? 0 };
      if (await saving.save({ id: s.currency, ...body }, (header) => core.PUT('/wallets/{currency}/cover', { params: { path: { currency: s.currency }, header }, body }))) done();
    }}>
      <Loaded from={chart}>{({ items }) => {
        const some = items.filter((a) => a.kind === 'asset' && !a.header && a.status === 'active');
        return (
          <Fields>
            <AccountField label="Account for the wallets only" required accounts={some} value={f.held_id} onChange={(x) => set('held_id', x ?? '')} problem={saving.at('held_id')} hint="Nothing else may be booked there" />
            <AccountField label="From where the money comes" required accounts={some} value={f.own_id} onChange={(x) => set('own_id', x ?? '')} problem={saving.at('own_id')} hint="Such as the bank account of the institution" />
          </Fields>
        );
      }}</Loaded>
      <CheckField label="The night books the difference by itself" checked={f.automatic} onChange={(e) => set('automatic', e.target.checked)} />
      <p className="soft">Choose this only when the money really moves at the bank each night, for example because both accounts are inside the institution.</p>
    </Form>
  );
}

function Move({ of: s, done, cancel }: { of: Sums; done: () => void; cancel: () => void }) {
  const missing = s.missing && !isNothing(s.missing) ? s.missing : undefined;
  const { f, set } = useForm({ way: (missing?.startsWith('-') ? 'back' : 'to_wallets') as Schemas['WalletMove']['way'], amount: missing ? amount(missing.replace('-', '')) : '', reference: '', note: '' }, move, `/wallets/${s.currency}/`);
  const [id] = useState(newId);
  const saving = useSaving();
  return (
    <Form right={move} title="Book what the bank moved" saving={saving} onCancel={cancel} fields={['way', 'amount', 'reference', 'note']} onSave={async () => {
      const empty = (['amount', 'reference'] as const).find((n) => !f[n].trim());
      if (empty) return saving.miss(empty);
      const body = { way: f.way, amount: typed(f.amount), reference: f.reference.trim(), note: f.note.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.POST('/wallets/{currency}/move', { params: { path: { currency: s.currency }, header }, body }))) done();
    }}>
      <Pills label="Which way" value={f.way} onChange={(x) => set('way', x)} options={[{ value: 'to_wallets', name: 'To the account of the wallets' }, { value: 'back', name: 'Back from it' }]} />
      <Fields>
        <TextField label={`Amount in ${s.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        <TextField label="Reference of the bank" required maxLength={100} autoComplete="off" value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={saving.at('reference')} />
        <TextField label="Note" wide maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}
