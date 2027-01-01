'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Chip, Fields, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import { bankKinds, checkDigits, home, lengthOf, named, signs, type Bank } from '../words';

const save = 'partners.bank.save';

/** Banks and wallets that clients can pay to. */
export function Banks() {
  const { makes } = useRights();
  const list = useLoad('banks', (signal) => core.GET('/banks', { signal }));
  const [chosen, setChosen] = useState<string | undefined>(() => corrected(save) && keyAfter(corrected(save)!.address, 'banks'));
  const of = list.data?.items.find((b) => b.id === chosen);
  return (
    <>
      <PageHead title="Bank list" crumb={<Link href={home}>Partner integrations</Link>}>{makes(save) && !chosen && <Button look="main" onClick={() => setChosen('new')}>Add a bank</Button>}</PageHead>
      {chosen && list.data && <BankForm key={chosen} id={chosen} of={of} done={() => { setChosen(undefined); list.again(); }} cancel={() => setChosen(undefined)} />}
      <Table label="Banks and wallets" rows={list.data?.items} rowKey={(b) => b.id} problem={list.problem?.text} empty="No bank yet. Clients can pay only to banks in this list." columns={[
        { name: 'Bank or wallet', cell: (b) => b.name },
        { name: 'Kind', cell: (b) => bankKinds[b.kind] },
        { name: 'Code', cell: (b) => b.code },
        { name: 'Number length', cell: (b) => lengthOf(b) },
        { name: 'Check', cell: (b) => checkDigits[b.check_digit] },
        { name: 'Only through', cell: (b) => b.partner?.name ?? 'Partner choice' },
        { name: 'Status', cell: (b) => <>{b.active ? <Chip tone="good">In use</Chip> : <Chip tone="off">Off</Chip>}{b.waits && <small> Request {b.waits.number} waits</small>}</> },
        ...(makes(save) ? [{ name: '', cell: (b: Bank) => <Button aria-label={`Change ${b.name}`} onClick={() => setChosen(b.id)}>Change</Button> }] : []),
      ]} />
    </>
  );
}

function BankForm({ id: chosen, of: b, done, cancel }: { id: string; of?: Bank; done: () => void; cancel: () => void }) {
  const [id] = useState(() => (chosen === 'new' ? newId() : chosen));
  const { f, set } = useForm({
    name: b?.name ?? '', short_name: b?.short_name ?? '', kind: b?.kind ?? 'bank' as Bank['kind'], code: b?.code ?? '', country: b?.country ?? '', number_least: String(b?.number_least ?? 13), number_most: String(b?.number_most ?? 13),
    number_signs: b?.number_signs ?? 'digits' as Bank['number_signs'], check_digit: b?.check_digit ?? 'none' as Bank['check_digit'], alias: b?.alias ?? false, partner_id: b?.partner?.id ?? '', active: b?.active ?? true,
  }, save);
  const countries = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  const partners = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const country = f.country || countries.data?.items[0]?.code || '';
  const saving = useSaving();
  const text = (name: 'name' | 'short_name' | 'code' | 'number_least' | 'number_most') => ({ required: true, value: String(f[name]), onChange: (e: { target: { value: string } }) => set(name, e.target.value), problem: saving.at(name) });
  return (
    <Form right={save} title={b ? b.name : 'Add a bank or wallet'} saving={saving} onCancel={cancel} fields={['name', 'short_name', 'code', 'country', 'number_least', 'number_most', 'check_digit', 'partner_id']} onSave={async () => {
      const empty = (['name', 'short_name', 'code'] as const).find((n) => !f[n].trim()) ?? (['number_least', 'number_most'] as const).find((n) => !Number(f[n]));
      if (empty) return saving.miss(empty);
      const body = { ...f, version: b?.version ?? 0, code: f.code.trim().toUpperCase(), country, number_least: Number(f.number_least), number_most: Number(f.number_most), partner_id: f.partner_id || undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/banks/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" maxLength={100} {...text('name')} />
        <TextField label="Short name" maxLength={30} {...text('short_name')} />
        <SelectField label="Kind" value={f.kind} onChange={(e) => set('kind', e.target.value as Bank['kind'])} options={named(bankKinds)} />
        <TextField label="Code" maxLength={20} hint="Such as the BIC" {...text('code')} />
        <SelectField label="Country" value={country} onChange={(e) => set('country', e.target.value)} problem={saving.at('country')} options={(countries.data?.items ?? []).map((c) => ({ value: c.code, name: c.name }))} />
        <TextField label="Shortest account number" inputMode="numeric" {...text('number_least')} />
        <TextField label="Longest account number" inputMode="numeric" {...text('number_most')} />
        <SelectField label="Characters" value={f.number_signs} onChange={(e) => set('number_signs', e.target.value as Bank['number_signs'])} options={named(signs)} />
        <SelectField label="Check digit" value={f.check_digit} onChange={(e) => set('check_digit', e.target.value as Bank['check_digit'])} options={named(checkDigits)} problem={saving.at('check_digit')} />
        <SelectField label="Only through" value={f.partner_id} onChange={(e) => set('partner_id', e.target.value)} options={[{ value: '', name: 'As the partner choice says' }, ...(partners.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} problem={saving.at('partner_id')} />
      </Fields>
      <CheckField label="Finds accounts by a phone number or a name" checked={f.alias} onChange={(e) => set('alias', e.target.checked)} />
      <CheckField label="In use" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
    </Form>
  );
}
