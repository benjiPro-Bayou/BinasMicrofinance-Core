'use client';

import { useState } from 'react';
import { Bars, Button, Card, Fields, Figures, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { services, type Partner } from '../words';

const [starting, stopping, opening] = ['partners.partner.start', 'partners.partner.stop', 'partners.service.open'];

/** Whether real payments go through this partner, and the buttons that change it. */
export function Running({ of: p, ready, again }: { of: Partner; ready: boolean; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState<string | undefined>(() => (corrected(starting) ? 'start' : corrected(opening)?.content ? (corrected(opening)!.content as { service: string }).service : undefined));
  const done = () => { setOpen(undefined); again(); };
  const on = p.state === 'on' || p.state === 'waits_for_start';
  return (
    <>
      {p.state === 'stopped' && <Note tone="bad">Stopped {p.stopped_at && fullTime(p.stopped_at)}: {p.stop_reason}. New payments do not go this way. Payments on their way are still finished.</Note>}
      {p.state === 'waits_for_start' && p.starts_at && <Note tone="wait">Real payments go through this partner from {fullTime(p.starts_at)}.</Note>}
      {p.services_stopped.map((s) => (
        <Note key={s} tone="bad">{services[s]} stopped by itself after too many failures. {makes(opening) && !p.waits && open !== s && <Button onClick={() => setOpen(s)}>Open {services[s].toLowerCase()} again</Button>}</Note>
      ))}
      {!open && !p.waits && (
        <div className="row">
          {!on && makes(starting) && <Button look="main" disabled={!ready} onClick={() => setOpen('start')}>{p.state === 'stopped' ? 'Start again' : 'Start real payments'}</Button>}
          {on && makes(stopping) && <Button onClick={() => setOpen('stop')}>Stop this partner</Button>}
        </div>
      )}
      {open === 'start' && <Start key={p.run} of={p} done={done} close={() => setOpen(undefined)} />}
      {open === 'stop' && <Stop of={p} done={done} close={() => setOpen(undefined)} />}
      {open && open !== 'start' && open !== 'stop' && <Open key={p.run} of={p} service={open as Schemas['PartnerServiceName']} done={done} close={() => setOpen(undefined)} />}
    </>
  );
}

type Props = { of: Partner; done: () => void; close: () => void };

function Start({ of: p, done, close }: Props) {
  const { f, set } = useForm({ starts_at: '' }, starting, p.id);
  const saving = useSaving(starting, p.id);
  return (
    <Form title="Start real payments" right={starting} saving={saving} fields={['starts_at']} onCancel={close} onSave={async () => {
      const body = { version: p.run, starts_at: f.starts_at ? new Date(f.starts_at).toISOString() : undefined };
      if (await saving.save(body, (header) => core.POST('/partners/{id}/start', { params: { path: { id: p.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="From" type="datetime-local" value={f.starts_at.slice(0, 16)} onChange={(e) => set('starts_at', e.target.value)} problem={saving.at('starts_at')} hint="Empty: as soon as it is approved" /></Fields>
      <Note>After the approval, real money of clients goes through {p.name}.</Note>
    </Form>
  );
}

function Stop({ of: p, done, close }: Props) {
  const { f, set } = useForm({ reason: '' });
  const saving = useSaving();
  return (
    <Form title="Stop this partner" right={stopping} atOnce action="Stop it now" saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      if (await saving.save(f, (header) => core.POST('/partners/{id}/stop', { params: { path: { id: p.id }, header }, body: f }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
      <Note>It stops at once. A second person looks at it afterwards, and starting again needs an approval.</Note>
    </Form>
  );
}

function Open({ of: p, service, done, close }: Props & { service: Schemas['PartnerServiceName'] }) {
  const { f, set } = useForm({ reason: '' }, opening, p.id);
  const saving = useSaving(opening, p.id);
  return (
    <Form title={`Open ${services[service].toLowerCase()} again`} right={opening} saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      if (!f.reason.trim()) return saving.miss('reason');
      const body = { version: p.run, service, reason: f.reason };
      if (await saving.save(body, (header) => core.POST('/partners/{id}/services', { params: { path: { id: p.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Why it works again" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
    </Form>
  );
}

/** How the partner is doing today. */
export function Health({ id }: { id: string }) {
  const health = useLoad(`partner health ${id}`, (signal) => core.GET('/partners/{id}/health', { params: { path: { id } }, signal }));
  useFresh(health.again);
  return (
    <Loaded from={health}>{(h) => h.away ? <Note tone="bad">The program that talks to partners does not answer. Payments wait and go on by themselves when it is back.</Note> : (
      <>
        <Figures items={[
          { name: 'Payments today', value: String(h.payments) }, { name: 'Paid', value: String(h.paid) }, { name: 'Refused', value: String(h.failed) }, { name: 'No clear answer', value: String(h.unknown) },
          { name: 'Usual time to answer', value: h.usual_ms === undefined ? 'Not known' : `${h.usual_ms} ms` },
        ]} />
        {h.payments > 0 && <Card title="Messages by hour"><Bars items={h.hours.filter((x) => x.count).map((x) => ({ name: `${String(x.hour).padStart(2, '0')}:00`, value: x.count, text: String(x.count) }))} /></Card>}
      </>
    )}</Loaded>
  );
}
