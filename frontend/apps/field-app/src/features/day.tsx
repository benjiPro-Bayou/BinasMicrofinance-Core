import React, { useState } from 'react';
import { t } from '@binas/languages';
import { Button, Buttons, Card, Facts, Field, FormCard, Group, H, Note, P, Row, Screen, Tabs, type Tone } from '@binas/ui-mobile';
import type { Plain } from '../data/merge';
import { add, holds } from '../data/queue';
import { paths, plusDays, staffId, today, useRead } from '../data/reads';
import { asks } from '../data/session';
import * as vault from '../data/vault';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import { useGo, useParams } from '../navigation/go';
import { DayField, isDay } from './clients';
import { Connection, EntryRow, Go, failed, loaded, useMine } from './parts';
import { addAmounts, amountText, codeOf, dayText, isZero, newId, since, useWork } from './say';

const visitState = (s: S['FieldVisitState']): [Tone, string] => ({ planned: ['wait', t('Planned')], done: ['good', t('Done')], missed: ['bad', t('Did not happen')] })[s] as [Tone, string];
/** The visits with what this phone changed and the office does not know yet. */
function useVisits() {
  const me = useStore((s) => s.me);
  const from = today();
  const path = me ? paths.visits(me.id, from, plusDays(from, 7)) : null;
  const read = useRead<S['FieldVisitList']>(path);
  const mine = useMine((e) => e.kind === 'visit');
  const list = new Map((read.data?.items ?? []).map((v) => [v.id, v]));
  for (const e of mine) { const b = e.body as unknown as S['FieldVisitInput']; const id = e.path.split('/').pop()!; list.set(id, { id, user: { id: me!.id, name: me!.name }, client: { id: b.client_id, name: e.title }, day: b.day, purpose: b.purpose, state: b.state, note: b.note, version: b.version }); }
  return { read, path, list: [...list.values()].sort((a, b) => a.day.localeCompare(b.day)) };
}
export function Today() {
  const go = useGo();
  const s = useStore((x) => x);
  const { read, list } = useVisits();
  const staff = staffId();
  const groups = useRead<S['GroupList']>(staff ? paths.groups('group', staff) : null);
  const sheet = useRead<S['CollectionStart']>(staff ? paths.sheet(staff) : null);
  const [tab, setTab] = useState<'today' | 'later'>('today');
  const now = today();
  const meets = (groups.data?.items ?? []).filter((g) => g.next_meeting && (tab === 'today' ? g.next_meeting <= now : g.next_meeting > now && g.next_meeting <= plusDays(now, 7)));
  const visits = list.filter((v) => (tab === 'today' ? v.day <= now : v.day > now));
  const due = sheet.data?.clients.filter((c) => c.loans.some((l) => !isZero(l.due))) ?? [];
  const held = holds(s);
  return (
    <Screen title={t('Today')} tabs actions={[{ icon: 'shield-check', label: t('Checks'), onPress: () => go.to('Inbox') }]}>
      <Connection />
      <Group>
        <Row icon="hand-coins" title={t('Clients who pay today')} value={String(due.length)} under={sheet.data ? `${sheet.data.currency} ${amountText(addAmounts(['0', ...due.flatMap((c) => c.loans.map((l) => l.due))]))}` : undefined} onPress={() => go.main('Collect')} />
        <Row icon="wallet" title={t('Cash with you')} amount={`${held.currency} ${amountText(held.amount)}`} onPress={() => go.to('Cash')} />
        <Row icon="alert-triangle" title={t('Late loans')} onPress={() => go.to('Late')} />
      </Group>
      <Tabs items={[['today', t('Today')], ['later', t('Next 7 days')]]} value={tab} onChange={setTab} />
      {meets.length ? <><H>{t('Meetings')}</H><Group>{meets.map((g) => <Row key={g.id} icon="users" title={g.name} sub={`${dayText(g.next_meeting!)}${g.time ? `, ${g.time}` : ''}`} onPress={() => go.to('Group', { id: g.id, name: g.name })} />)}</Group></> : null}
      <H>{t('Visits')}</H>
      {loaded(read.data || !list.length ? read : { ...read, data: { items: [] } as S['FieldVisitList'] }, () => (visits.length ? <Group>{visits.map((v) => <Row key={v.id} icon="map-pin" title={v.client.name} sub={v.purpose} under={dayText(v.day)} chip={visitState(v.state)} onPress={() => go.to('Visit', { visit: v })} />)}</Group> : <P center>{t('No visit is planned.')}</P>))}
      <Button kind="plain" icon="plus" label={t('Plan a visit')} onPress={() => go.to('VisitNew')} />
    </Screen>
  );
}
export function VisitNew() {
  const go = useGo();
  const p = useParams('VisitNew');
  const [day, setDay] = useState(today());
  const [purpose, setPurpose] = useState('');
  const w = useWork();
  if (!p.client) return <Screen title={t('Plan a visit')} onBack={go.back}><Note>{t('Open the client first, then choose: Plan a visit.')}</Note><Button label={t('My clients')} onPress={() => go.main('Clients')} /></Screen>;
  return (
    <Screen title={t('Plan a visit')} onBack={go.back}>
      <Group><Row icon="user" title={p.name ?? ''} /></Group>
      <FormCard><DayField need label={t('Day')} value={day} onChange={setDay} tried /><Field need label={t('Purpose')} value={purpose} onChange={setPurpose} max={200} /></FormCard>
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} off={!isDay(day) || !purpose.trim()} onPress={() => void w.run(async () => { await add({ kind: 'visit', client: p.client, title: p.name ?? '', sub: purpose.trim(), method: 'PUT', path: `/field-visits/${newId()}`, body: { version: 0, client_id: p.client!, day, purpose: purpose.trim(), state: 'planned' } satisfies S['FieldVisitInput'] }); go.back(); })} />
    </Screen>
  );
}
export function Visit() {
  const go = useGo();
  const { visit: v } = useParams('Visit');
  const { path } = useVisits();
  const client = useRead<S['ClientFull']>(paths.client(v.client.id));
  const waits = useMine((e) => e.path === `/field-visits/${v.id}`);
  const [note, setNote] = useState(v.note ?? '');
  const w = useWork();
  const seen = { client_id: v.client.id, day: v.day, purpose: v.purpose, state: v.state, note: v.note };
  const end = (state: S['FieldVisitState']) => w.run(async () => { await add({ kind: 'visit', client: v.client.id, title: v.client.name, sub: v.purpose, method: 'PUT', path: `/field-visits/${v.id}`, from: path ?? undefined, seen: seen as Plain, body: { ...seen, version: v.version, state, note: note.trim() || undefined } satisfies S['FieldVisitInput'] }); go.back(); });
  const home = client.data?.details.addresses?.find((a) => a.current);
  return (
    <Screen title={v.client.name} onBack={go.back}>
      <Card><Facts bare rows={[[t('Day'), dayText(v.day)], [t('Purpose'), v.purpose], [t('State'), visitState(v.state)[1]], [t('Phone'), client.data?.client.mobile ?? t('None')], [t('Address'), [home?.street, home?.city, ...(home?.areas ?? [])].filter(Boolean).join(', ') || t('None')]]} /></Card>
      {waits.length ? <Group>{waits.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Group> : null}
      <Buttons>
        <Button icon="hand-coins" label={t('Take money')} onPress={() => go.to('Take', { client: v.client.id, name: v.client.name })} />
        <Button kind="plain" icon="user" label={t('Open the client')} onPress={() => go.to('Client', { id: v.client.id, name: v.client.name })} />
      </Buttons>
      {v.state === 'planned' && !waits.length ? (
        <>
          <FormCard><Field label={t('What happened')} value={note} onChange={setNote} lines={3} max={1000} /></FormCard>
          {failed(w.error)}
          <Buttons><Go label={t('The visit is done')} busy={w.busy} onPress={() => void end('done')} /><Button kind="plain" label={t('It did not happen')} disabled={w.busy} onPress={() => void end('missed')} /></Buttons>
        </>
      ) : v.note ? <P>{v.note}</P> : null}
    </Screen>
  );
}
export function More() {
  const go = useGo();
  return (
    <Screen title={t('More')} tabs>
      <Connection />
      <Group>
        <Row icon="shield-check" title={t('Checks')} sub={t('What waits for your yes, and your own requests')} onPress={() => go.to('Inbox')} />
        <Row icon="pie-chart" title={t('My work')} sub={t('Figures of your clients and reports')} onPress={() => go.to('Work')} />
        <Row icon="users" title={t('Groups and centers')} onPress={() => go.to('Groups')} />
        <Row icon="alert-triangle" title={t('Late loans')} onPress={() => go.to('Late')} />
        <Row icon="repeat" title={t('On this phone')} sub={t('What waits to be sent')} onPress={() => go.to('Waits')} />
        <Row icon="settings" title={t('Settings')} onPress={() => go.to('Settings')} />
      </Group>
    </Screen>
  );
}
/** The own figures, with the time when the office counted them. */
export function Work() {
  const go = useGo();
  const staff = staffId();
  const clients = useRead<S['ClientList']>(staff ? `/clients?staff=${staff}&limit=100` : null);
  const late = useRead<S['LateLoanList']>(staff ? paths.late(staff) : null);
  const mine = useRead<S['LoanApplicationList']>(paths.applications(useStore((s) => s.me?.id ?? '')));
  const reports = useRead<S['ReportList']>(paths.reports);
  const taken = useStore((s) => s.line).filter((e) => e.money && e.at.slice(0, 10) === new Date().toISOString().slice(0, 10));
  return (
    <Screen title={t('My work')} onBack={go.back}>
      <Card><Facts bare rows={[[t('My clients'), String(clients.data?.count ?? '')], [t('Late loans'), String(late.data?.items.length ?? '')], [t('Taken today on this phone'), amountText(addAmounts(['0', ...taken.map((e) => e.money!.amount)]))]]} /></Card>
      <H>{t('My loan applications')}</H>
      {loaded(mine, (d) => (d.items.length ? <Group>{d.items.map((a) => <Row key={a.id} icon="file-text" title={a.client.name} sub={a.product.name} amount={`${a.currency} ${amountText(a.amount)}`} under={dayText(a.asked_on)} />)}</Group> : <P center>{t('Nothing here.')}</P>))}
      {codeOf(reports.error) === 'not_allowed' ? null : <H>{t('Reports')}</H>}
      {codeOf(reports.error) === 'not_allowed' ? null : loaded(reports, (d) => <Group>{d.items.filter((r) => !r.by_account).slice(0, 20).map((r) => <Report key={r.id} r={r} day={d.business_date} />)}</Group>)}
    </Screen>
  );
}
/** A report of the office. The last answer stays on the phone with its time. */
function Report({ r, day }: { r: S['Report']; day: string }) {
  const [got, setGot] = useState<S['ReportResult'] | null>(null);
  const [old, setOld] = useState(false);
  const w = useWork();
  const name = `report ${r.id}`;
  const run = () => w.run(async () => {
    const choices: S['ReportChoices'] = r.dates === 'none' ? {} : r.dates === 'day' ? { day } : { from: `${day.slice(0, 8)}01`, to: day };
    try {
      const { body } = await asks<S['ReportResult']>({ method: 'POST', path: `/reports/${r.id}/run`, number: newId(), body: { choices } satisfies S['ReportRunInput'] });
      await vault.keep(name, body);
      setGot(body);
      setOld(false);
    } catch (e) {
      const last = await vault.take<S['ReportResult']>(name);
      if (!last) throw e;
      setGot(last);
      setOld(true);
    }
  });
  const first = got ? [...got.rows.slice(0, 20), ...(got.totals ? [got.totals] : [])] : [];
  return (
    <>
      <Row icon="pie-chart" title={r.name} sub={w.busy ? t('One moment') : r.description} onPress={() => (got ? setGot(null) : void run())} />
      {failed(w.error)}
      {got ? <Card pad={12}>{old ? <P>{t('No connection. This is how it was {when}.', { when: since(got.made_at) })}</P> : <P>{t('Counted {when}', { when: since(got.made_at) })}</P>}{first.map((row, i) => <Facts key={i} bare rows={row.map((x, k): [string, string] => [got.columns[k]?.name ?? '', got.columns[k]?.type === 'number' ? amountText(x ?? '') : x ?? '']).filter(([, x]) => x)} />)}{got.more ? <P>{t('There is more in the portal.')}</P> : null}</Card> : null}
    </>
  );
}
