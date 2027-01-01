'use client';

import Link from 'next/link';
import { useState } from 'react';
import { dayText, fields, newId, paperName, squares, until, uses, type CodeApp, type Input, type MyData as Data, type Permission, type PhoneOfClient, type RecoveryCodes, type WebCode } from '@binas/client-parts';
import { t } from '@binas/languages';
import { Button, Card, CheckField, Note, SelectField, Table, TextArea, TextField } from '@binas/ui-web';
import { Box, CodeField, codeFrom, Failed, Form, loaded, Page, Pairs, Send, State, TestCode, useMine, useWork, WithCode, type Pair } from '../shared/kit';
import { mine, set, signOut, useBank } from '../shared/state';
import { Language } from './gate';

/** Who is signed in, and how the way in is kept safe. */
export function Profile() {
  const { me, start } = useBank();
  return (
    <Page title={t('Profile and safety')}>
      <div className="beside">
        <div className="stack"><SecondStep /><Password /></div>
        <div className="stack">
          <Card title={me!.name}>
            <Pairs rows={[[t('Number of this access'), me!.number], [t('You are signed out after'), t('{n} minutes without doing anything', { n: Math.round(me!.idle_seconds / 60) })], !!me!.lower_most && !!me!.lower_until && [t('The most in a day until {day}', { day: dayText(me!.lower_until) }), `${me!.lower_currency ?? ''} ${me!.lower_most}`]]} />
            <p className="row"><Link href="/my-data">{t('My data')}</Link><Link href="/phones">{t('My phones')}</Link></p>
          </Card>
          <Card title={t('Settings')}><div className="stack"><Language /><Hide /></div></Card>
          <Note>{t('We never ask for your PIN, your password or a code. Not by phone, not by SMS and not here.')}</Note>
          {start?.test && <p className="soft">{t('Test copy')}</p>}
        </div>
      </div>
    </Page>
  );
}
function Hide() {
  const { me } = useBank();
  const w = useWork();
  const on = !!me!.settings.hide_amounts;
  return <><CheckField label={t('Hide amounts when I sign in')} checked={on} disabled={w.busy} onChange={() => w.run(async () => { await mine('PUT', '/me/settings', { hide_amounts: !on } satisfies Input['settings']); set({ me: { ...me!, settings: { ...me!.settings, hide_amounts: !on } } }); })} /><Failed text={w.error} /></>;
}

type Doing = 'set up' | 'take away' | 'new codes';
/** The second step at the sign in and before each payment: an app that makes codes, or SMS. */
function SecondStep() {
  const app = useMine<CodeApp>('/me/app');
  const [doing, setDoing] = useState<Doing>();
  const [codes, setCodes] = useState<string[]>();
  const shows = async (got?: RecoveryCodes) => { setCodes(got?.codes); setDoing(undefined); await app.again(); };
  return (
    <Card title={t('The second step')}>
      <p>{t('Besides your password we ask for a code at each sign in, and before money goes to somebody else.')}</p>
      {codes && <Recovery codes={codes} onDone={() => setCodes(undefined)} />}
      {loaded(app, (a) => (
        <>
          <Pairs rows={[[t('The code comes from'), a.linked ? t('Your authenticator app') : t('SMS to your mobile number')], a.linked && [t('Recovery codes that are left'), String(a.recovery)]]} />
          {a.linked && a.recovery < 3 && !codes && <Note tone="wait">{t('You have few recovery codes left. Make new ones.')}</Note>}
          {doing === 'set up' ? <SetUp onDone={shows} onBack={() => setDoing(undefined)} />
            : doing === 'take away' ? <WithCode danger action={t('Take the app away')} onBack={() => setDoing(undefined)} onCode={async (pin) => { await mine('POST', '/me/app/unlink', { pin }); await shows(); }}><p>{t('After that the codes come by SMS again.')}</p></WithCode>
              : doing === 'new codes' ? <WithCode action={t('Make new recovery codes')} onBack={() => setDoing(undefined)} onCode={async (pin) => shows(await mine<RecoveryCodes>('POST', '/me/recovery-codes', { pin }))}><p>{t('The old ones do not work any more then.')}</p></WithCode>
                : <div className="row">{a.linked ? <><Button onClick={() => setDoing('new codes')}>{t('Make new recovery codes')}</Button><Button look="danger" onClick={() => setDoing('take away')}>{t('Take the app away')}</Button></> : <Button look="main" onClick={() => setDoing('set up')}>{t('Use an authenticator app')}</Button>}</div>}
          {!a.linked && !doing && <p className="soft">{t('You can use Google Authenticator or another app of this kind. It works without a network. You do not have to.')}</p>}
        </>
      ))}
    </Card>
  );
}
function SetUp({ onDone, onBack }: { onDone: (codes: RecoveryCodes) => Promise<void>; onBack: () => void }) {
  const [made, setMade] = useState<CodeApp>();
  const [sms, setSms] = useState<WebCode>();
  const [f, setF] = useState({ fresh: '', code: '' });
  const w = useWork();
  const starts = () => w.run(async () => { setMade(await mine<CodeApp>('POST', '/me/app')); setSms(await mine<WebCode>('POST', '/me/code')); });
  if (!made?.key || !made.address) return <div className="stack"><p>{t('Install the app on your phone first. Then we show a picture that it scans.')}</p><Failed text={w.error} /><div className="row"><Button look="main" disabled={w.busy} onClick={starts}>{w.busy ? t('One moment') : t('Show the picture')}</Button><Button onClick={onBack}>{t('Back')}</Button></div></div>;
  const code = squares(made.address);
  return (
    <Form label={t('Use an authenticator app')} onSend={() => { if (f.fresh.length === 6 && f.code.length === 6) void w.run(async () => onDone(await mine<RecoveryCodes>('POST', '/me/app/link', f))); }}>
      <p>{t('Scan this picture with the authenticator app. When you cannot scan it, write the key into the app.')}</p>
      <svg className="qr-own" role="img" aria-label={t('Picture for the authenticator app')} viewBox={`0 0 ${code.size} ${code.size}`}><path d={code.path} fill="#0a1740" /></svg>
      <p className="key">{made.key.replace(/(.{4})/g, '$1 ').trim()}</p>
      <CodeField label={t('Code that the app shows now')} value={f.fresh} onChange={(fresh) => setF({ ...f, fresh })} />
      {sms && <p>{codeFrom(sms)}</p>}
      <CodeField label={t('Code from the SMS')} value={f.code} onChange={(x) => setF({ ...f, code: x })} />
      {sms?.test_code && <TestCode code={sms.test_code} />}
      <Failed text={w.error} />
      <div className="row"><Send label={t('Use this app')} busy={w.busy} off={f.fresh.length < 6 || f.code.length < 6} /><Button onClick={onBack}>{t('Back')}</Button></div>
    </Form>
  );
}
/** They are shown once. */
const Recovery = ({ codes, onDone }: { codes: string[]; onDone: () => void }) => (
  <section className="stack" aria-label={t('Recovery codes')}>
    <h3>{t('Recovery codes')}</h3>
    <Note tone="wait">{t('Write these codes down now and keep them in a safe place. We show them only once. Each one works one time in place of the app.')}</Note>
    <ul className="codes">{codes.map((c) => <li key={c}>{c}</li>)}</ul>
    <div className="row"><Button onClick={() => print()}>{t('Print')}</Button><Button look="main" onClick={onDone}>{t('I have written them down')}</Button></div>
  </section>
);

function Password() {
  const [f, setF] = useState({ now: '', next: '', again: '' });
  const [done, setDone] = useState(false);
  const w = useWork();
  const differ = !!f.again && f.next !== f.again;
  return (
    <Card title={t('Change my password')}>
      {done && <Note tone="good">{t('Your password is changed.')}</Note>}
      <Form label={t('Change my password')} onSend={() => { if (f.now && f.next.length >= 8 && f.next === f.again) void w.run(async () => { await mine('POST', '/me/secret', { what: 'password', old: f.now, new: f.next } satisfies Input['secret']); setF({ now: '', next: '', again: '' }); setDone(true); }); }}>
        <TextField label={t('Current password')} required type="password" autoComplete="current-password" value={f.now} onChange={(e) => { setDone(false); setF({ ...f, now: e.target.value }); }} />
        <TextField label={t('New password')} required type="password" autoComplete="new-password" hint={t('At least 8 characters')} value={f.next} onChange={(e) => setF({ ...f, next: e.target.value })} />
        <TextField label={t('Repeat new password')} required type="password" autoComplete="new-password" value={f.again} problem={differ ? t('The two passwords are not the same.') : undefined} onChange={(e) => setF({ ...f, again: e.target.value })} />
        <Failed text={w.error} />
        <Send label={t('Change password')} busy={w.busy} off={!f.now || f.next.length < 8 || f.next !== f.again} />
      </Form>
      <p className="soft">{t('The app uses the same password for a new phone. Your PIN can be changed only in the app.')}</p>
    </Card>
  );
}

const STATE: Record<string, () => string> = { started: () => t('On the way'), waiting: () => t('On the way'), active: () => t('Active'), blocked: () => t('Blocked'), removed: () => t('Removed'), refused: () => t('Refused') };
/** Everything that can reach the accounts, and how to stop it. */
export function Phones() {
  const list = useMine<{ items: PhoneOfClient[] }>('/me/phones');
  const [stops, setStops] = useState<PhoneOfClient>();
  const [what, setWhat] = useState<'lost' | 'stolen' | 'sold'>('lost');
  return (
    <Page title={t('My phones')}>
      <p>{t('One phone at a time can use the app. This online banking stands beside it.')}</p>
      {loaded(list, ({ items }) => (
        <Table label={t('My phones')} rows={items} rowKey={(p) => p.registration} empty={t('There is no phone.')} columns={[
          { name: t('Phone'), cell: (p) => (p.web ? t('Online banking') : p.model) }, { name: t('Number'), cell: (p) => p.number }, { name: t('Since'), cell: (p) => (p.since ? dayText(p.since) : '') },
          { name: t('State'), cell: (p) => <State of={[p.state === 'active' ? 'good' : p.state === 'blocked' || p.state === 'refused' ? 'bad' : 'info', STATE[p.state]?.() ?? p.state]} /> },
          { name: t('Change'), cell: (p) => (['active', 'started', 'waiting'].includes(p.state) ? <Button look="danger" onClick={() => setStops(p)}>{p.this ? t('Take this access away') : p.web ? t('Block online banking') : t('Block this phone')}</Button> : '') },
        ]} />
      ))}
      {stops && (
        <Box title={stops.this ? t('Take this access away') : stops.web ? t('Online banking') : stops.model} onClose={() => setStops(undefined)}>
          {stops.this ? <Note tone="wait">{t('You are signed out. To use online banking again, you prove once more who you are.')}</Note> : <Note tone="wait">{t('Blocking works at once. Money can still come in, and you can still repay your loan.')}</Note>}
          {!stops.this && <SelectField label={t('What happened')} value={what} options={[{ value: 'lost', name: t('Lost') }, { value: 'stolen', name: t('Stolen') }, { value: 'sold', name: t('Sold') }]} onChange={(e) => setWhat(e.target.value as 'lost')} />}
          <WithCode danger action={stops.this ? t('Sign out and remove') : t('Block it now')} onBack={() => setStops(undefined)} onCode={async (pin) => {
            await mine('POST', `/me/phones/${stops.registration}/stop`, { reason: stops.this ? 'by_client' : what, pin } satisfies Input['stop']);
            if (stops.this) await signOut(); else { await list.again(); setStops(undefined); }
          }} />
        </Box>
      )}
    </Page>
  );
}

/** What is known about the client, and for what it may be used. */
export function MyData() {
  const data = useMine<Data>('/my-data');
  const [now, setNow] = useState<Partial<Record<Permission['what'], boolean>>>({});
  const w = useWork();
  const give = (what: Permission['what'], given: boolean) => { setNow((x) => ({ ...x, [what]: given })); void w.run(async () => { try { await mine('PUT', '/my-data/permissions', { what, given }); await data.again(); } catch (e) { setNow((x) => ({ ...x, [what]: !given })); throw e; } }); };
  return (
    <Page title={t('My data')}>
      {loaded(data, (d) => (
        <div className="beside">
          <div className="stack">
            <Card title={d.name}><Pairs rows={([[t('Name in your language'), d.local_name], [t('Client number'), d.number], [t('Born on'), d.born_on && dayText(d.born_on)], [t('Mobile number'), d.mobile], [t('Email'), d.email ?? t('None')], [t('Address'), d.address ?? t('None')], [t('Work'), d.work], [t('Branch'), d.branch], [t('Looked after by'), d.officer]] satisfies Pair[])} /></Card>
            {d.papers.length > 0 && <Card title={t('Papers')}><Pairs rows={d.papers.map((p): Pair => [paperName(p.kind), [p.number, p.valid_until ? until(p.valid_until) : ''].filter(Boolean).join(', ')])} /></Card>}
            <Card title={t('What you allow')}><div className="stack">{d.permissions.map((p) => { const [title, sub] = uses()[p.what]; return <div key={p.what}><CheckField label={title} checked={now[p.what] ?? p.given} disabled={w.busy} onChange={(e) => give(p.what, e.target.checked)} />{sub && <small className="soft">{sub}</small>}</div>; })}<Failed text={w.error} /><p className="soft">{t('You can take a yes back at any time. It counts at once. For your accounts themselves and for the law we keep what we must.')}</p></div></Card>
          </div>
          <Wrong />
        </div>
      ))}
    </Page>
  );
}
function Wrong() {
  const [id, setId] = useState(newId);
  const [f, setF] = useState({ what: fields()[0]!.id, note: '' });
  const [sent, setSent] = useState(false);
  const w = useWork();
  const phone = f.what === 'mobile';
  return (
    <Card title={t('Something is wrong')}>
      <Form label={t('Something is wrong')} onSend={() => { if (!phone && f.note.trim()) void w.run(async () => { await mine('POST', '/requests', { id, what: 'data', details: { field: f.what, note: f.note.trim() } } satisfies Input['request']); setId(newId()); setF({ ...f, note: '' }); setSent(true); }); }}>
        <SelectField label={t('What is wrong')} required value={f.what} options={fields().map((x) => ({ value: x.id, name: x.label }))} onChange={(e) => { setSent(false); setF({ ...f, what: e.target.value as typeof f.what }); }} />
        {phone ? <><Note tone="wait">{t('A new mobile number is changed only at a branch, with your ID. So nobody else can take your account.')}</Note><p><Link href="/branches">{t('See the branches')}</Link></p></> : <TextArea label={t('How is it right?')} required maxLength={500} value={f.note} onChange={(e) => { setSent(false); setF({ ...f, note: e.target.value }); }} />}
        {!phone && <p className="soft">{t('A person at your branch looks at it. Bring the paper when your name or your ID changed.')}</p>}
        <Failed text={w.error} />
        {sent && <Note tone="good">{t('We have it. You find it under "My requests".')}</Note>}
        {!phone && <Send label={t('Send')} busy={w.busy} off={!f.note.trim()} />}
      </Form>
    </Card>
  );
}
