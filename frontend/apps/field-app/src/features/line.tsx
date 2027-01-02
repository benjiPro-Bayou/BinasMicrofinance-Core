import React, { useState } from 'react';
import { t } from '@binas/languages';
import { Button, Buttons, Card, Facts, Field, FormCard, Group, H, Note, P, Row, Screen, Select, Tabs } from '@binas/ui-mobile';
import { again, answerClash, sync, takeBack } from '../data/queue';
import { paths, useRead } from '../data/reads';
import { asks } from '../data/session';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import { useGo, useParams } from '../navigation/go';
import { EntryRow, Go, failed, loaded, stateChip } from './parts';
import { amountText, newId, since, useWork, why } from './say';

/** What is on this phone: what waits, what the office said no to, and what was sent. */
export function Waits() {
  const go = useGo();
  const { line, sending, online, seen, loading } = useStore((s) => s);
  const open = line.filter((e) => e.state === 'refused' || e.state === 'clash');
  const waits = line.filter((e) => e.state === 'waits');
  const sent = [...line.filter((e) => e.state === 'sent' || e.state === 'asked')].reverse();
  const rows = (list: typeof line) => <Group>{list.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Group>;
  return (
    <Screen title={t('On this phone')} onBack={go.back}>
      <Card><Facts bare rows={[[t('Connection'), online ? t('Connected') : t('None')], [t('The office answered last'), seen ? since(seen) : t('Never')], [t('Wait to be sent'), String(waits.length)]]} /></Card>
      {loading ? <Note>{t('Your day comes to the phone: {done} of {all}', { ...loading })}</Note> : null}
      <Button icon="repeat" label={sending ? t('Sending') : t('Send and bring my day')} disabled={sending || !!loading} onPress={() => void sync(true)} />
      {open.length ? <><H>{t('These need you')}</H>{rows(open)}</> : null}
      <H>{t('Waits to be sent')}</H>
      {waits.length ? rows(waits) : <P center>{t('Everything is sent')}</P>}
      {sent.length ? <><H>{t('Sent in the last days')}</H>{rows(sent.slice(0, 50))}</> : null}
    </Screen>
  );
}
const NAMES: Record<string, () => string> = { mobile: () => t('Mobile number'), email: () => t('Email'), addresses: () => t('Address'), 'person.profession': () => t('Profession'), 'person.marital_status': () => t('Marital status'), 'work.monthly_income': () => t('Income a month'), state: () => t('State'), note: () => t('Note'), day: () => t('Day'), purpose: () => t('Purpose') };
const shown = (v: unknown): string => {
  if (v === undefined || v === null || v === '') return t('Nothing');
  if (Array.isArray(v)) return v.map(shown).join('; ');
  if (typeof v === 'object') return Object.entries(v).filter(([k, x]) => typeof x === 'string' && x && !['type', 'settlement'].includes(k)).map(([, x]) => x).join(', ') || t('Nothing');
  const came: Record<string, () => string> = { present: () => t('Came'), late: () => t('Came late'), absent: () => t('Did not come'), leave: () => t('Said before that they cannot come') };
  return came[String(v)]?.() ?? String(v);
};
export function EntryPage() {
  const go = useGo();
  const { id } = useParams('EntryPage');
  const e = useStore((s) => s.line).find((x) => x.id === id);
  const first = useStore((s) => s.line).find((x) => x.id === e?.needs);
  const group = useRead<S['GroupFull']>(e?.kind === 'meeting' && e.clashes?.length ? paths.group(e.client!) : null);
  const [mine, setMine] = useState<Record<string, boolean>>({});
  const [sure, setSure] = useState(false);
  const w = useWork();
  if (!e) return <Screen title={t('On this phone')} onBack={go.back}><P center>{t('This is not on the phone any more.')}</P></Screen>;
  const label = (at: string) => NAMES[at]?.() ?? group.data?.members.find((m) => m.id === at)?.name ?? at.replace(/[._]/g, ' ');
  return (
    <Screen title={e.title} onBack={go.back}>
      <Group><Row icon="file-text" title={e.sub} under={since(e.at)} amount={e.money ? `${e.money.currency} ${amountText(e.money.amount)}` : undefined} chip={stateChip(e.state)} /></Group>
      {e.state === 'waits' && first && first.state !== 'sent' ? <Note>{t('This waits until the office said yes to the client.')}</Note> : e.state === 'waits' ? <P>{t('It is safe on this phone and goes to the office with the next connection.')}</P> : null}
      {e.state === 'asked' ? <P>{t('The office has it. Somebody there says yes or no. You find the answer under Checks, My requests.')}</P> : null}
      {e.state === 'refused' ? <Note kind="bad">{why(e.error ?? '', e.field)}</Note> : null}
      {e.state === 'clash' ? (
        <>
          <Note kind="warn">{t('Somebody else changed the same thing in the meantime. What only you changed is kept. Choose what is right here.')}</Note>
          <FormCard>{(e.clashes ?? []).map((c) => <Select key={c.at} label={label(c.at)} value={c.at in mine ? (mine[c.at] ? 'mine' : 'theirs') : ''} options={[{ id: 'mine', label: shown(c.mine), sub: t('What you wrote') }, { id: 'theirs', label: shown(c.theirs), sub: t('What the office has now') }]} onChange={(x) => setMine({ ...mine, [c.at]: x === 'mine' })} />)}</FormCard>
          <Go label={t('Save')} busy={w.busy} off={(e.clashes ?? []).some((c) => !(c.at in mine))} onPress={() => void w.run(async () => { await answerClash(e, mine); go.back(); })} />
        </>
      ) : null}
      {e.kind === 'client' ? <Group><Row icon="file-text" title={t('Ask for a loan')} onPress={() => go.to('LoanNew', { client: e.id, name: e.title, needs: e.id })} /><Row icon="piggy-bank" title={t('Open a savings account')} onPress={() => go.to('SavingsNew', { client: e.id, name: e.title, needs: e.id })} /></Group> : null}
      {failed(w.error)}
      <Buttons>
        {e.state === 'refused' ? <Button label={t('Send it again')} onPress={() => void w.run(async () => { await again(e.id); go.back(); })} /> : null}
        {e.money ? null : ['waits', 'refused', 'clash'].includes(e.state) ? <Button kind="danger" label={sure ? t('Yes, throw it away') : t('Throw it away')} onPress={() => { if (!sure) { setSure(true); return; } void w.run(async () => { await takeBack(e.id); go.back(); }); }} /> : null}
      </Buttons>
      {e.money ? <P>{t('Money that you took cannot be thrown away here. A mistake is corrected at the branch, and a second person looks at it.')}</P> : null}
    </Screen>
  );
}

const approvalState = (s: S['ApprovalState']) => s.replace(/_/g, ' ');
/** What the officer may check, and the own requests. */
export function Inbox() {
  const go = useGo();
  const [tab, setTab] = useState<'check' | 'mine'>('check');
  const list = useRead<S['ApprovalList']>(tab === 'check' ? paths.check : paths.mine);
  return (
    <Screen title={t('Checks')} onBack={go.back}>
      <Tabs items={[['check', t('I check')], ['mine', t('My requests')]]} value={tab} onChange={setTab} />
      {loaded(list, (d) => (d.items.length ? <Group>{d.items.map((a) => <Row key={a.id} icon="shield-check" title={a.action_text} sub={a.name || a.maker} under={since(a.asked_at)} amount={a.amount ? amountText(a.amount) : undefined} chip={tab === 'mine' ? [a.state === 'approved' ? 'good' : a.state === 'waiting' ? 'wait' : 'bad', approvalState(a.state)] : undefined} onPress={() => go.to('Ask', { id: a.id })} />)}</Group> : <P center>{t('Nothing here.')}</P>))}
    </Screen>
  );
}
export function Ask() {
  const go = useGo();
  const { id } = useParams('Ask');
  const full = useRead<S['ApprovalFull']>(paths.request(id));
  const online = useStore((s) => s.online);
  const [reason, setReason] = useState('');
  const w = useWork();
  const say = (answer: S['ApprovalAnswerInput']['answer']) => w.run(async () => { await asks({ method: 'POST', path: `/requests/${id}/answer`, number: newId(), body: { answer, reason: reason.trim() || undefined } satisfies S['ApprovalAnswerInput'] }); go.back(); });
  return (
    <Screen title={t('Request')} onBack={go.back}>
      {loaded(full, (d) => (
        <>
          <Card><Facts bare rows={[[t('What'), d.request.action_text], ...(d.request.name ? [[t('Who or what'), d.request.name] as [string, string]] : []), ...(d.request.amount ? [[t('Amount'), amountText(d.request.amount)] as [string, string]] : []), [t('Asked by'), d.request.maker], [t('Time'), since(d.request.asked_at)], [t('State'), approvalState(d.request.state)]]} /></Card>
          {d.note ? <P>{d.note}</P> : null}
          {d.lines.map((l, i) => <Card key={i}><Facts bare rows={l.values.map((v): [string, string] => [v.field.replace(/_/g, ' '), v.new ?? '']).slice(0, 30)} /></Card>)}
          {d.may_answer ? online ? (
            <>
              <FormCard><Field label={t('Reason')} value={reason} onChange={setReason} lines={2} max={500} hint={t('Needed for a no')} /></FormCard>
              {failed(w.error)}
              <Buttons>
                <Go label={t('Yes')} busy={w.busy} onPress={() => void say('approve')} />
                <Button kind="plain" label={t('Give it back')} disabled={w.busy || !reason.trim()} onPress={() => void say('send_back')} />
                <Button kind="danger" label={t('No')} disabled={w.busy || !reason.trim()} onPress={() => void say('reject')} />
              </Buttons>
            </>
          ) : <Note>{t('An answer needs a connection.')}</Note> : d.why_not ? <P>{d.why_not}</P> : null}
        </>
      ))}
    </Screen>
  );
}
