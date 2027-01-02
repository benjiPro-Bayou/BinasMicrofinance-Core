import React, { useEffect, useState } from 'react';
import { t } from '@binas/languages';
import { Button, Buttons, Card, Check, Facts, Field, FormCard, Group as Box, H, Note, P, Row, Screen, Select } from '@binas/ui-mobile';
import type { Plain } from '../data/merge';
import { add } from '../data/queue';
import { MY_CLIENTS, kept, paths, staffId, today, useRead, type Kept } from '../data/reads';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import * as vault from '../data/vault';
import { useGo, useParams } from '../navigation/go';
import { DayField, clientState, isDay } from './clients';
import { EntryRow, Go, failed, loaded, useForm, useMine } from './parts';
import { dayText, newId, useWork } from './say';

const Rows = ({ list }: { list: S['Group'][] }) => {
  const go = useGo();
  return <Box>{list.map((g) => <Row key={g.id} icon="users" title={g.name} sub={g.next_meeting ? t('Meets on {day}', { day: dayText(g.next_meeting) }) : g.number} value={g.kind === 'center' ? t('{n} groups', { n: g.groups ?? 0 }) : t('{n} members', { n: g.members })} chip={g.status === 'active' ? undefined : clientState(g.status)} onPress={() => go.to('Group', { id: g.id, name: g.name })} />)}</Box>;
};
export function Groups() {
  const go = useGo();
  const groups = useRead<S['GroupList']>(paths.groups('group', staffId()));
  const centers = useRead<S['GroupList']>(paths.groups('center', staffId()));
  const mine = useMine((e) => e.kind === 'group');
  return (
    <Screen title={t('Groups and centers')} onBack={go.back}>
      {mine.length ? <Box>{mine.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Box> : null}
      <H>{t('Groups')}</H>
      {loaded(groups, (d) => (d.items.length ? <Rows list={d.items} /> : <P center>{t('No group of yours.')}</P>))}
      <H>{t('Centers')}</H>
      {loaded(centers, (d) => (d.items.length ? <Rows list={d.items} /> : <P center>{t('No center of yours.')}</P>))}
      <Button kind="plain" icon="plus" label={t('New group or center')} onPress={() => go.to('GroupNew')} />
    </Screen>
  );
}
export function Group() {
  const go = useGo();
  const p = useParams('Group');
  const full = useRead<S['GroupFull']>(paths.group(p.id));
  const mine = useMine((e) => e.client === p.id);
  return (
    <Screen title={p.name} onBack={go.back}>
      {mine.length ? <Box>{mine.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Box> : null}
      {loaded(full, (d) => {
        const center = d.group.kind === 'center';
        const day = [...d.missing_lists, ...d.next_meetings].find((x) => x <= today());
        return (
          <>
            <Card><Facts bare rows={[[t('Number'), d.group.number], [t('Branch'), d.group.office.name], ...(d.group.center ? [[t('Center'), d.group.center.name] as [string, string]] : []), ...(d.schedule ? [[t('Meets at'), `${d.schedule.time}${d.schedule.place ? `, ${d.schedule.place}` : ''}`] as [string, string]] : []), ...(d.next_meetings[0] ? [[t('Next meeting'), dayText(d.next_meetings[0])] as [string, string]] : [])]} /></Card>
            {center ? null : (
              <Buttons>
                <Button icon="hand-coins" label={t('Collection sheet')} onPress={() => go.to('Sheet', { group: d.group.id, name: d.group.name })} />
                <Button kind="plain" icon="clipboard-check" label={t('Who came')} onPress={() => go.to('Meeting', { id: d.group.id, name: d.group.name, day: day ?? today() })} />
              </Buttons>
            )}
            <H>{center ? t('Groups') : t('Members')}</H>
            <Box>{d.members.map((m) => <Row key={m.id} letters={m.name.slice(0, 2).toUpperCase()} title={m.name} sub={[m.number, ...m.roles].join(' · ')} onPress={() => (center ? go.to('Group', { id: m.id, name: m.name }) : go.to('Client', { id: m.id, name: m.name }))} />)}</Box>
          </>
        );
      })}
    </Screen>
  );
}
const CAME: S['Attendance'][] = ['present', 'late', 'absent', 'leave'];
const cameText = (a: S['Attendance']) => ({ present: t('Came'), late: t('Came late'), absent: t('Did not come'), leave: t('Said before that they cannot come') })[a];
export function Meeting() {
  const go = useGo();
  const p = useParams('Meeting');
  const [day, setDay] = useState(p.day);
  const full = useRead<S['GroupFull']>(paths.group(p.id));
  const path = `/groups/${p.id}/meetings/${day}`;
  const list = useRead<S['GroupMeetingFull']>(isDay(day) ? path : null);
  const [came, setCame] = useState<Record<string, S['Attendance']>>({});
  const w = useWork();
  const known = Object.fromEntries((list.data?.members ?? []).filter((m) => m.came).map((m) => [m.id, m.came!]));
  const now = { ...known, ...came };
  const save = () => w.run(async () => {
    await add({ kind: 'meeting', client: p.id, title: p.name, sub: t('Meeting on {day}', { day: dayText(day) }), method: 'PUT', path, from: path, seen: known as Plain, body: { version: list.data?.version ?? 0, members: Object.entries(now).map(([id, x]) => ({ id, came: x })) } satisfies S['GroupMeetingInput'] });
    go.back();
  });
  return (
    <Screen title={t('Who came')} onBack={go.back}>
      <FormCard><DayField label={t('Day of the meeting')} value={day} onChange={setDay} tried /></FormCard>
      {loaded(full, (d) => (
        <>
          <Button kind="plain" icon="check" label={t('All came')} onPress={() => setCame(Object.fromEntries(d.members.map((m) => [m.id, 'present' as const])))} />
          <FormCard>{d.members.map((m) => <Select key={m.id} label={m.name} value={now[m.id] ?? ''} options={CAME.map((a) => ({ id: a, label: cameText(a) }))} onChange={(x) => setCame({ ...came, [m.id]: x as S['Attendance'] })} />)}</FormCard>
          {failed(w.error)}
          <Go label={t('Save')} busy={w.busy} off={!Object.keys(came).length || !isDay(day)} onPress={() => void save()} />
        </>
      ))}
    </Screen>
  );
}
export function GroupNew() {
  const go = useGo();
  const me = useStore((s) => s.me);
  const [kind, setKind] = useState<S['GroupKind']>('group');
  const [repeats, setRepeats] = useState<S['GroupSchedule']['repeats']>('week');
  const [members, setMembers] = useState<string[]>([]);
  const [people, setPeople] = useState<{ id: string; name: string }[]>([]);
  const [find, setFind] = useState('');
  const form = useRead<S['ClientForm']>(paths.clientForm());
  const f = useForm({ name: '', starts: '', time: '09:00', place: '', leader: '', role: '' });
  const w = useWork();
  useEffect(() => {
    setMembers([]);
    if (kind === 'group') vault.take<Kept<S['Client'][]>>(MY_CLIENTS).then((d) => setPeople((d?.data ?? []).filter((c) => c.status === 'active' && c.kind === 'person'))).catch(() => {});
    else kept<S['GroupList']>(paths.groups('group', staffId())).then((d) => setPeople((d?.data.items ?? []).filter((g) => !g.center))).catch(() => {});
  }, [kind]);
  const rules = form.data?.rules;
  const roles = (form.data?.lists as Record<string, string[]> | undefined)?.group_role ?? [];
  const few = kind === 'group' && !!rules && (members.length < rules.group_least || members.length > rules.group_most);
  const time = /^([01]\d|2[0-3]):[0-5]\d$/.test(f.f.time);
  const ok = !!f.f.name.trim() && time && isDay(f.f.starts) && !few;
  const save = () => w.run(async () => {
    const id = newId();
    const role = f.f.leader && (f.f.role || roles[0]);
    await add({ id, kind: 'group', client: id, title: f.f.name.trim(), sub: kind === 'group' ? t('New group') : t('New center'), method: 'PUT', path: `/groups/${id}`, body: { version: 0, kind, name: f.f.name.trim(), office_id: me!.office.id, staff_id: staffId() || undefined, members, roles: role ? [{ member_id: f.f.leader, role }] : [], schedule: { starts_on: f.f.starts, time: f.f.time, repeats, every: 1, place: f.f.place.trim() || undefined } } satisfies S['GroupInput'] });
    go.back();
  });
  const shown = people.filter((c) => members.includes(c.id) || c.name.toLowerCase().includes(find.trim().toLowerCase())).slice(0, 30);
  return (
    <Screen title={t('New group or center')} onBack={go.back}>
      <FormCard>
        <Select label={t('What it is')} value={kind} options={[{ id: 'group', label: t('A group of clients') }, { id: 'center', label: t('A center of groups') }]} onChange={setKind} />
        <Field need label={t('Name')} value={f.f.name} onChange={f.up('name')} error={f.need('name')} caps="words" max={100} />
        <DayField need label={t('First meeting')} value={f.f.starts} onChange={f.up('starts')} tried={f.tried} />
        <Field need label={t('Time')} value={f.f.time} onChange={f.up('time')} error={f.tried && !time ? t('Write it like 09:30.') : undefined} />
        <Select label={t('Meets every')} value={repeats} options={[{ id: 'day', label: t('Day') }, { id: 'week', label: t('Week') }, { id: 'month', label: t('Month') }]} onChange={setRepeats} />
        <Field label={t('Place')} value={f.f.place} onChange={f.up('place')} max={200} />
      </FormCard>
      <H>{kind === 'group' ? t('Members') : t('Groups')}</H>
      {kind === 'group' && rules ? <P>{t('{least} to {most} members. {n} are chosen.', { least: rules.group_least, most: rules.group_most, n: members.length })}</P> : null}
      <Field label={t('Look for a name')} value={find} onChange={setFind} />
      <FormCard>{shown.map((c) => <Check key={c.id} label={c.name} value={members.includes(c.id)} onChange={(x) => setMembers(x ? [...members, c.id] : members.filter((m) => m !== c.id))} />)}</FormCard>
      {kind === 'group' && members.length && roles.length ? <FormCard><Select label={t('Leader')} value={f.f.leader} options={[{ id: '', label: t('Nobody yet') }, ...people.filter((c) => members.includes(c.id)).map((c) => ({ id: c.id, label: c.name }))]} onChange={f.up('leader')} /><Select label={t('Task')} value={f.f.role || roles[0]!} options={roles.map((r) => ({ id: r, label: r }))} onChange={f.up('role')} /></FormCard> : null}
      {f.tried && few ? <Note kind="bad">{t('The number of members does not fit.')}</Note> : null}
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} onPress={() => { f.setTried(true); if (ok) void save(); }} />
    </Screen>
  );
}
