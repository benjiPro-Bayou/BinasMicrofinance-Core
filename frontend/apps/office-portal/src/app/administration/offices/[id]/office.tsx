'use client';

import { useState } from 'react';
import { Button, Card, CheckField, Chip, Confirm, Details, Fields, FindField, Note, PageHead, Table, Tabs, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { findStaff, useForm, useLoad, useSaving } from '../../../../shared/data';
import { Went, Form, fullDay, Loaded } from '../../../../shared/parts';
import { Can, useRights } from '../../../../shared/me';
import { ExtraFields } from '../../../../shared/settings/extra';

type Office = Schemas['Office'];
type Service = Schemas['Service'];

export function Office({ id }: { id: string }) {
  const office = useLoad(id, (signal) => core.GET('/offices/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={office}>
      {(o) => (
        <>
          <PageHead title={o.name} crumb="Offices">{o.closed_on ? <Chip tone="off">Closed</Chip> : <Chip tone="good">Open</Chip>}</PageHead>
          <Tabs label="Office" items={[
            { name: 'General', content: <General office={o} again={office.again} /> },
            { name: 'Edit', content: o.closed_on ? <Note>A closed office stays as it is.</Note> : <Edit key={o.version} office={o} again={office.again} /> },
            { name: 'Extra fields', content: <ExtraFields of="offices" id={o.id} /> },
            { name: 'Places', content: (
              <Table label="Places" rows={o.places} rowKey={(p) => p.from} empty="The top office belongs to nobody." columns={[
                { name: 'Belongs to', cell: (p) => p.office.name },
                { name: 'From', cell: (p) => fullDay(p.from) },
              ]} />
            ) },
          ]} />
        </>
      )}
    </Loaded>
  );
}

const map = (d?: Schemas['OfficeDetails']) => d?.latitude && d.longitude ? `${d.latitude}, ${d.longitude}` : '';

function General({ office: o, again }: { office: Office; again: () => void }) {
  const [asking, setAsking] = useState(false);
  const saving = useSaving('organisation.office.close');
  const d = o.details;
  const some = (v?: string) => v || 'Not given';
  return (
    <>
      <Card title="Office">
        <Details items={[
          ['Level', o.level.name], ['Belongs to', o.belongs_to?.name ?? 'None'], ['Code', o.external_id], ['Country', o.country_code],
          ['Opened on', fullDay(o.opened_on)], ...(o.closed_on ? [['Closed on', fullDay(o.closed_on)] as [string, string]] : []),
          ['Manager', some(o.manager?.name)], ['Staff', o.staff], ['Offices below', o.offices_below],
          ['Street', some(d?.street)], ['City', some(d?.city)], ['Phone', some(d?.phone)], ['Place on the map', some(map(d))],
        ]} />
      </Card>
      <NumberCodes office={o} />
      {!!d?.services?.length && <Table label="Services and hours" rows={d.services} rowKey={(s) => s.name} columns={[
        { name: 'Service', cell: (s) => s.name },
        { name: 'Open', cell: (s) => s.open ? 'Yes' : 'No' },
        { name: 'Hours', cell: (s) => s.open ? `${s.opens} to ${s.closes}` : '' },
      ]} />}
      <Went saving={saving} />
      {!o.closed_on && o.belongs_to && <Can make="organisation.office.close"><div className="row"><Button look="danger" onClick={() => setAsking(true)}>Close this office</Button></div></Can>}
      <Confirm open={asking} title={`Close ${o.name}?`} action="Send for approval" danger busy={saving.busy} onClose={() => setAsking(false)} onConfirm={async () => {
        const body = { version: o.version };
        const done = await saving.save({ close: o.id, ...body }, (header) => core.PUT('/offices/{id}/closing', { params: { path: { id: o.id }, header }, body }));
        setAsking(false);
        if (done) again();
      }}>
        A closed office cannot be opened again, and its code is not used for another office.
      </Confirm>
    </>
  );
}

/** The codes that stand for this office inside account numbers. */
function NumberCodes({ office: o }: { office: Office }) {
  const { sees, makes } = useRights();
  return sees('numbers.office_code.view') ? <Codes office={o} may={!o.closed_on && makes('numbers.office_code.add')} /> : null;
}

function Codes({ office: { id }, may }: { office: Office; may: boolean }) {
  const [code, setCode] = useState('');
  const saving = useSaving('numbers.office_code.add');
  const list = useLoad(`codes ${id}`, (signal) => core.GET('/offices/{id}/number-codes', { params: { path: { id } }, signal }));
  return (
    <Card title="Code in account numbers">
      <Loaded from={list}>{({ codes }) => <p className="num">{codes.map((c) => String(c).padStart(4, '0')).join(', ') || 'It gets one with its first account.'}</p>}</Loaded>
      {may && (
        <>
          <Fields><TextField label="One more code" type="number" min={1} value={code} onChange={(e) => setCode(e.target.value)} hint="Empty takes the next free one. Needed only when an old system has its own codes" problem={saving.at('code')} /></Fields>
          {!saving.at('code') && <Went saving={saving} />}
          <div className="row"><Button disabled={saving.busy} onClick={async () => {
            const body = code ? { code: Number(code) } : {};
            if (await saving.save({ codes: id, ...body }, (header) => core.POST('/offices/{id}/number-codes', { params: { path: { id }, header }, body }))) { setCode(''); list.again(); }
          }}>Ask for one more code</Button></div>
        </>
      )}
    </Card>
  );
}

function Edit({ office: o, again }: { office: Office; again: () => void }) {
  const d = o.details ?? {};
  const { f, set } = useForm({
    name: o.name, external_id: o.external_id, opened_on: o.opened_on, street: d.street ?? '', city: d.city ?? '', phone: d.phone ?? '', latitude: d.latitude ?? '', longitude: d.longitude ?? '',
    manager: o.manager as Choice | undefined, services: d.services ?? ([] as Service[]),
  }, 'organisation.office.save');
  const shown = useLoad('settings', (signal) => core.GET('/settings', { signal })).data?.items.find((s) => s.name === 'show_address_fields')?.on ?? true;
  const saving = useSaving();
  const { at } = saving;
  const change = (i: number, s: Partial<Service>) => set('services', f.services.map((old, n) => n === i ? { ...old, ...s } : old));
  return (
    <Form right="organisation.office.save" title="Edit the office" saving={saving} onSave={async () => {
      const { street, city, phone, latitude, longitude, services, manager, ...rest } = f;
      const body = { ...rest, version: o.version, level_id: o.level.id, country_code: o.country_code, manager_id: manager?.id, details: { street, city, phone, latitude, longitude, services } };
      if (await saving.save({ id: o.id, ...body }, (header) => core.PUT('/offices/{id}', { params: { path: { id: o.id }, header }, body }))) again();
    }} fields={['name', 'external_id', 'opened_on', 'manager_id', 'details.phone', 'details.latitude', 'details.longitude']}>
      <Fields>
        <TextField label="Office name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <TextField label="Code" required maxLength={20} value={f.external_id} onChange={(e) => set('external_id', e.target.value.toUpperCase())} problem={at('external_id')} />
        <TextField label="Opened on" type="date" required value={f.opened_on} onChange={(e) => set('opened_on', e.target.value)} problem={at('opened_on')} />
        <FindField label="Manager" value={f.manager} onChange={(c) => set('manager', c)} find={findStaff} problem={at('manager_id')} />
        {shown && <>
          <TextField label="Street" maxLength={120} value={f.street} onChange={(e) => set('street', e.target.value)} />
          <TextField label="City" maxLength={80} value={f.city} onChange={(e) => set('city', e.target.value)} />
          <TextField label="Phone" type="tel" maxLength={30} value={f.phone} onChange={(e) => set('phone', e.target.value)} problem={at('details.phone')} />
          <TextField label="Latitude" inputMode="decimal" value={f.latitude} onChange={(e) => set('latitude', e.target.value)} problem={at('details.latitude')} />
          <TextField label="Longitude" inputMode="decimal" value={f.longitude} onChange={(e) => set('longitude', e.target.value)} problem={at('details.longitude')} />
        </>}
      </Fields>
      <h3>Services and hours</h3>
      {f.services.map((s, i) => (
        <Fields key={i}>
          <TextField label="Service" maxLength={40} value={s.name} onChange={(e) => change(i, { name: e.target.value })} />
          <TextField label="Opens" type="time" value={s.opens} onChange={(e) => change(i, { opens: e.target.value })} problem={at(`details.services.${i}.opens`)} />
          <TextField label="Closes" type="time" value={s.closes} onChange={(e) => change(i, { closes: e.target.value })} />
          <CheckField label="Open" checked={s.open} onChange={(e) => change(i, { open: e.target.checked })} />
          <Button onClick={() => set('services', f.services.filter((_, n) => n !== i))}>Remove {s.name || 'this service'}</Button>
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set('services', [...f.services, { name: '', open: true, opens: '08:00', closes: '17:00' }])}>Add a service</Button></div>
    </Form>
  );
}
