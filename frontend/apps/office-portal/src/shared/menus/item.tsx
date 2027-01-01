'use client';

import { useState } from 'react';
import { Button, ButtonLink, CheckField, Fields, FindField, Pills, SelectField, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { named, services } from '../../app/administration/integrations/words';
import { TextsField } from './texts';
import { accountKinds, flat, formsHome, iconOptions, nameOf, opens, portals, withForms, type At, type Full, type Item, type Who } from './words';

type Named = Schemas['Named'];
const none = { value: '', name: 'Choose' };

/** One item: what it opens, who sees it, and what happens while its partner does not work. */
export function ItemForm({ of, items, at, x, set, moveTo, problem }: {
  of: Full; items: Item[]; at: At; x: Item; set: (next: Item) => void; moveTo: (group: At) => void; problem: (field: string) => string | undefined;
}) {
  const { menu } = of.menu;
  const { sees } = useRights();
  const partners = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const forms = useLoad('menu forms', (signal) => core.GET('/menu-forms', { signal }));
  const portal = portals.includes(menu);
  const kinds = (Object.keys(opens) as Item['opens'][]).filter((k) => (portal ? (at.length === 1) === (k === 'group') : true) && (k !== 'form' || withForms.includes(menu)) && (k !== 'link' || menu !== 'ussd') && (k !== 'group' || at.length === 1 || menu === 'ussd' || x.opens === k));
  const taken = new Set(flat(items).flatMap((i) => (i.x !== x && i.x.screen ? [i.x.screen] : [])));
  const groups = flat(items).filter((g) => g.x.opens === 'group' && !g.at.join('.').startsWith(at.join('.')));
  const partner = partners.data?.items.find((p) => p.id === x.partner_id);
  const depends = x.opens === 'form' || (x.opens !== 'group' && !!x.partner_id);
  const off = x.when_off ?? { hide: false, when_low: false };
  const target = (
    <>
      <TextsField label="Name" languages={of.languages} value={x.names} onChange={(names) => set({ ...x, names })} problem={problem('names')} required most={40} />
      <Fields>
        <SelectField label="Icon" value={x.icon} onChange={(e) => set({ ...x, icon: e.target.value })} options={iconOptions} />
        {x.opens !== 'group' && <SelectField label="Inside group" value={at.slice(0, -1).join('.')} onChange={(e) => moveTo(e.target.value ? e.target.value.split('.').map(Number) : [])} options={[...(portal ? [] : [{ value: '', name: 'None' }]), ...groups.map((g) => ({ value: g.at.join('.'), name: nameOf(g.x) }))]} />}
        <SelectField label="Opens" value={x.opens} disabled={kinds.length < 2} onChange={(e) => set({ ...x, opens: e.target.value as Item['opens'] })} options={kinds.map((value) => ({ value, name: opens[value] }))} problem={problem('opens')} />
        {x.opens === 'screen' && <SelectField label="Page" required value={x.screen ?? ''} onChange={(e) => set({ ...x, screen: e.target.value })} problem={problem('screen')} options={[none, ...of.screens.filter((s) => !taken.has(s.screen)).map((s) => ({ value: s.screen, name: `${s.group}: ${s.name}${s.waits ? ' (comes later)' : ''}` }))]} />}
        {x.opens === 'form' && <SelectField label="Form" required value={x.form_id ?? ''} onChange={(e) => set({ ...x, form_id: e.target.value || undefined })} problem={problem('form_id')} options={[none, ...(forms.data?.items ?? []).filter((f) => f.active).map((f) => ({ value: f.id, name: `${f.name}, ${f.partner.name}` }))]} />}
        {x.opens === 'link' && <TextField label="Address" required type="url" maxLength={300} value={x.link ?? ''} onChange={(e) => set({ ...x, link: e.target.value })} problem={problem('link')} hint="Starts with https://" />}
        {(x.opens === 'screen' || x.opens === 'link') && <SelectField label="Needs the partner" value={x.partner_id ?? ''} onChange={(e) => set({ ...x, partner_id: e.target.value || undefined, service: undefined })} problem={problem('partner_id')} options={[{ value: '', name: 'No partner' }, ...(partners.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} />}
        {x.partner_id && depends && x.opens !== 'form' && <SelectField label="Service" required value={x.service ?? ''} onChange={(e) => set({ ...x, service: (e.target.value || undefined) as Item['service'] })} problem={problem('service')} options={[none, ...named(services)]} />}
      </Fields>
      {menu !== 'ussd' && <TextsField label="Help" languages={of.languages} value={x.help ?? {}} onChange={(help) => set({ ...x, help })} problem={problem('help')} hint="One line below the name, if it is needed" />}
      {x.opens === 'form' && sees('menus.form.view') && <div className="row"><ButtonLink href={x.form_id ? `${formsHome}/${x.form_id}` : formsHome}>{x.form_id ? 'Open the form' : 'All forms'}</ButtonLink></div>}
    </>
  );
  return (
    <Tabs label={nameOf(x)} items={[
      { name: 'Item', content: target },
      { name: 'Who sees it', content: <WhoForm of={of} who={x.who ?? {}} set={(who) => set({ ...x, who })} problem={problem('who')} /> },
      ...(depends ? [{ name: 'When it is down', content: (
        <>
          <Pills label={`While ${partner?.name ?? 'the partner'} does not work`} value={off.hide ? 'hide' : 'show'} onChange={(v) => set({ ...x, when_off: { ...off, hide: v === 'hide' } })} options={[{ value: 'show', name: 'Show it, turned off' }, { value: 'hide', name: 'Hide it' }]} />
          {!off.hide && <TextsField label="Message" languages={of.languages} value={off.texts ?? {}} onChange={(texts) => set({ ...x, when_off: { ...off, texts } })} problem={problem('when_off')} required />}
          <CheckField label="Turn it off already when little money lies with the partner" checked={off.when_low} onChange={(e) => set({ ...x, when_off: { ...off, when_low: e.target.checked } })} />
        </>
      ) }] : []),
    ]} />
  );
}

/** What is empty counts for everybody. */
function WhoForm({ of, who, set, problem }: { of: Full; who: Who; set: (next: Who) => void; problem?: string }) {
  const staff = of.menu.for === 'staff';
  const { menu } = of.menu;
  const rules = useLoad('client levels', async (signal) => (staff ? { data: undefined } : core.GET('/client-rules', { signal })));
  const [names, setNames] = useState<Record<string, string>>({});
  const offices = who.offices ?? [];
  const unknown = offices.filter((id) => !names[id]);
  const known = useLoad(`offices ${unknown.join()}`, async (signal) => {
    if (!unknown.length) return { data: [] as Named[] };
    const found = await Promise.all(unknown.map((id) => core.GET('/offices/{id}', { params: { path: { id } }, signal })));
    return { data: found.flatMap((f) => (f.data ? [{ id: f.data.id, name: f.data.name }] : [])) };
  });
  const office = (id: string) => names[id] ?? known.data?.find((o) => o.id === id)?.name ?? 'Office';
  return (
    <>
      <p className="soft">What is empty counts for everybody. Who does not fit does not see the item, and its page is closed for them.</p>
      {problem && <p className="field-problem" role="alert">{problem}</p>}
      <Fields>
        {!staff && <SelectField label="Level of the client" value={String(who.level ?? '')} onChange={(e) => set({ ...who, level: Number(e.target.value) || undefined })} options={[{ value: '', name: 'Any' }, ...(rules.data?.levels ?? []).map((l, n) => ({ value: String(n + 1), name: `${l.name} or higher` }))]} />}
        {!staff && <TextField label="Citizens of" value={(who.countries ?? []).join(' ')} onChange={(e) => set({ ...who, countries: e.target.value.toUpperCase().split(/[^A-Z]+/).filter(Boolean) })} hint="Codes with two letters, such as ET KE" />}
        <TextField label="From" type="date" value={who.from ?? ''} onChange={(e) => set({ ...who, from: e.target.value || undefined })} />
        <TextField label="Until" type="date" value={who.until ?? ''} onChange={(e) => set({ ...who, until: e.target.value || undefined })} />
        {(menu === 'client-app' || menu === 'field-app') && <TextField label="Oldest version of the app" value={who.oldest_app ?? ''} onChange={(e) => set({ ...who, oldest_app: e.target.value.trim() || undefined })} hint="Such as 2.0" />}
        <FindField label="Add an office" value={undefined} find={findOffices} onChange={(c) => { if (!c) return; setNames((now) => ({ ...now, [c.id]: c.name })); if (!offices.includes(c.id)) set({ ...who, offices: [...offices, c.id] }); }} hint="With all offices below it" />
      </Fields>
      {offices.length > 0 && <div className="row">{offices.map((id) => <Button key={id} onClick={() => set({ ...who, offices: offices.filter((o) => o !== id) })}>Remove {office(id)}</Button>)}</div>}
      {staff && <Several label="Roles" options={of.roles.map((r) => ({ value: r.id, name: r.name }))} value={who.roles ?? []} set={(roles) => set({ ...who, roles })} />}
      {!staff && <Several label="Clients with one of these accounts" options={named(accountKinds)} value={who.account_kinds ?? []} set={(account_kinds) => set({ ...who, account_kinds })} />}
    </>
  );
}

const Several = <T extends string>({ label, options, value, set }: { label: string; options: { value: T; name: string }[]; value: T[]; set: (next: T[]) => void }) => (
  <fieldset className="choose">
    <legend>{label}</legend>
    {options.map((o) => <CheckField key={o.value} label={o.name} checked={value.includes(o.value)} onChange={(e) => set(e.target.checked ? [...value, o.value] : value.filter((v) => v !== o.value))} />)}
  </fieldset>
);
