'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { textOf } from '@binas/staff-web/menus/form-fields';
import { iconOf } from '@binas/staff-web/menus/icons';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import { TextsField } from '../../../shared/menus/texts';
import { named } from '../integrations/words';

type App = Schemas['MiniApp'];
const [save, stop] = ['miniapps.app.save', 'miniapps.app.stop'];

const categories: Record<App['category'], string> = { food: 'Food', transport: 'Transport', bills: 'Bills', shopping: 'Shopping', family: 'Family', health: 'Health', school: 'School', fun: 'Free time', other: 'Other' };
const asks: Record<App['asks'][number], string> = { name: 'The name of the client', phone: 'The phone number of the client' };
/** The pictures that the client app knows. */
const pictures = { LayoutGrid: 'Squares', Car: 'Car', ShoppingBag: 'Shopping bag', Package: 'Parcel', Gift: 'Gift', HeartPulse: 'Health', BookOpen: 'Book', GraduationCap: 'School', Plane: 'Travel', Tv: 'Television', House: 'House', Lightbulb: 'Lamp', Droplets: 'Water', Receipt: 'Receipt' };

/** Apps of other companies that open inside the client app. */
export function MiniApps() {
  const { makes } = useRights();
  const list = useLoad('mini-apps', (signal) => core.GET('/mini-apps', { signal }));
  const [chosen, setChosen] = useState<string | undefined>(() => corrected(save) && keyAfter(corrected(save)!.address, 'mini-apps'));
  const [off, setOff] = useState<App>();
  const close = () => { setChosen(undefined); setOff(undefined); };
  const done = () => { close(); list.again(); };
  const of = list.data?.items.find((a) => a.id === chosen);
  return (
    <>
      <PageHead title="Mini apps" crumb="Partners">{makes(save) && !chosen && !off && <Button look="main" onClick={() => setChosen('new')}>Add a mini app</Button>}</PageHead>
      <Note>Other companies make these apps. Clients open them in the client app and pay on our own screen with the PIN. The company never sees the PIN, the balance or the phone.</Note>
      {chosen && list.data && <AppForm key={chosen} id={chosen} of={of} done={done} cancel={close} />}
      {off && <Stop key={off.id} of={off} done={done} cancel={close} />}
      <Table label="Mini apps" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No mini app yet. Clients do not see the page for them before there is one." columns={[
        { name: 'Mini app', cell: (a) => { const Icon = iconOf(a.icon); return <span className="row"><Icon size={18} aria-hidden />{textOf(a.names)}</span>; } },
        { name: 'Company', cell: (a) => a.partner.name },
        { name: 'Address', cell: (a) => a.address },
        { name: 'May ask for', cell: (a) => a.asks.map((x) => asks[x]).join(', ') || 'Nothing' },
        { name: 'Clients', right: true, cell: (a) => a.clients },
        { name: 'Status', cell: (a) => <>{a.active ? <Chip tone="good">In the client app</Chip> : <Chip tone="off">Off</Chip>}{a.stopped_why && <small> {a.stopped_why}</small>}{a.waits && <small> Request {a.waits.number} waits</small>}</> },
        ...(makes(save) || makes(stop) ? [{ name: '', cell: (a: App) => (
          <span className="row">
            {makes(save) && <Button aria-label={`Change ${textOf(a.names)}`} onClick={() => { setOff(undefined); setChosen(a.id); }}>Change</Button>}
            {makes(stop) && a.active && <Button aria-label={`Turn off ${textOf(a.names)}`} onClick={() => { setChosen(undefined); setOff(a); }}>Turn off</Button>}
          </span>
        ) }] : []),
      ]} />
    </>
  );
}

function AppForm({ id: chosen, of: a, done, cancel }: { id: string; of?: App; done: () => void; cancel: () => void }) {
  const [id] = useState(() => (chosen === 'new' ? newId() : chosen));
  const { f, set } = useForm({
    partner_id: a?.partner.id ?? '', names: a?.names ?? {} as App['names'], texts: a?.texts ?? {} as App['texts'], icon: a?.icon ?? 'LayoutGrid', address: a?.address ?? 'https://', category: a?.category ?? 'other' as App['category'],
    asks: a?.asks ?? [] as App['asks'], position: String(a?.position ?? 1), active: a?.active ?? true,
  }, save);
  const partners = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const menu = useLoad('menu client-app', (signal) => core.GET('/menus/{menu}', { params: { path: { menu: 'client-app' } }, signal }));
  const languages = menu.data?.languages ?? [];
  const saving = useSaving();
  return (
    <Form right={save} title={a ? textOf(a.names) : 'Add a mini app'} saving={saving} onCancel={cancel} fields={['partner_id', 'names', 'texts', 'address', 'position', 'asks']} onSave={async () => {
      const main = languages[0]?.language ?? 'en';
      const empty = (['partner_id', 'address'] as const).find((n) => !f[n].trim()) ?? (!f.names[main]?.trim() ? 'names' as const : !Number(f.position) ? 'position' as const : undefined);
      if (empty) return saving.miss(empty);
      const body = { ...f, version: a?.version ?? 0, address: f.address.trim(), position: Number(f.position) };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/mini-apps/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <TextsField label="Name" required most={30} languages={languages} value={f.names} onChange={(x) => set('names', x)} problem={saving.at('names')} hint="At most 30 characters, it stands under the picture" />
      <TextsField label="What it is for" most={100} languages={languages} value={f.texts} onChange={(x) => set('texts', x)} problem={saving.at('texts')} />
      <Fields>
        <SelectField label="Company that gets the money" required value={f.partner_id} onChange={(e) => set('partner_id', e.target.value)} options={[{ value: '', name: 'Choose' }, ...(partners.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} problem={saving.at('partner_id')} />
        <TextField label="Address of its page" required wide maxLength={300} autoComplete="off" value={f.address} onChange={(e) => set('address', e.target.value)} problem={saving.at('address')} hint="Begins with https://" />
        <SelectField label="Picture" value={f.icon} onChange={(e) => set('icon', e.target.value)} options={named(pictures)} />
        <SelectField label="Its payments count as" value={f.category} onChange={(e) => set('category', e.target.value as App['category'])} options={named(categories)} />
        <TextField label="Place in the list" required inputMode="numeric" maxLength={3} value={f.position} onChange={(e) => set('position', e.target.value)} problem={saving.at('position')} />
      </Fields>
      {named(asks).map(({ value, name }) => (
        <CheckField key={value} label={`It may ask for: ${name.toLowerCase()}`} checked={f.asks.includes(value)} onChange={(e) => set('asks', e.target.checked ? [...f.asks, value] : f.asks.filter((x) => x !== value))} />
      ))}
      <p className="soft">The company gets this only from clients who agreed in the client app. They can take it back.</p>
      <CheckField label="In the client app" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
    </Form>
  );
}

function Stop({ of: a, done, cancel }: { of: App; done: () => void; cancel: () => void }) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form title={`Turn off ${textOf(a.names)}`} right={stop} atOnce action="Turn it off now" saving={saving} fields={['reason']} onCancel={cancel} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      if (await saving.save(f, (header) => core.POST('/mini-apps/{id}/stop', { params: { path: { id: a.id }, header }, body: f }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>It is gone from every phone within a minute, and nothing can be paid in it any more. Money that the company gives back still arrives. A second person looks at it afterwards, and turning it on again needs an approval.</Note>
    </Form>
  );
}
