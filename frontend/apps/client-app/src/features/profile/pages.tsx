import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { t, type LanguageId } from '@binas/languages';
import { Button, Chip, Field, FormCard, Group, H, Mark, Note, P, Pairs, Radio, Row, Screen, Select, Switch, Tap, Txt, buzz, color, round, tick, type AppLook } from '@binas/ui-mobile';
import type { PhoneOfClient } from '../../data/server';
import * as session from '../../data/session';
import { hideAgain, set, showBanner, useStore, userNow } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { codeOf, dayText, useWork, why } from '../say';
import { PinPage, TwicePin, useOffered } from '../signin/pages';

const LOOKS: { id: AppLook; title: () => string; sub: () => string; back: string; line: string }[] = [
  { id: 'fancy', title: () => t('Fancy'), sub: () => t('Blue and gold'), back: '#0A1740', line: '#EBD9B0' },
  { id: 'light', title: () => t('Light'), sub: () => t('Blue and white'), back: '#0B62D6', line: '#FFFFFF' },
];

export function Settings() {
  const go = useGo();
  const s = useStore((x) => x);
  const user = useStore(userNow);
  const offered = useOffered();
  // The app changes at once. When the server does not hear it, the choice still stays on this phone.
  const save = (what: Parameters<typeof session.saveSettings>[0]) => { session.saveSettings(what).catch((e) => showBanner(t('The choice is only on this phone.'), why(e), 'alert-triangle')); };
  return (
    <Screen title={t('Settings')} onBack={go.back}>
      <FormCard>
        <Select<LanguageId> label={t('Language')} value={s.language} onChange={(language) => { set({ language, languageChosen: true }); save({ language }); }} options={offered.map((l) => ({ id: l.id, label: l.own, sub: l.english || undefined }))} />
        <View style={{ gap: 7 }}>
          <Txt size={13.5} w="semi">{t('Mode')}</Txt>
          <View style={{ flexDirection: 'row', gap: 12 }} accessibilityRole="radiogroup">
            {LOOKS.map((l) => (
              <Tap key={l.id} onPress={() => { tick(); set({ look: l.id }); save({ look: l.id }); }} role="radio" state={{ checked: s.look === l.id }} label={l.title()} style={{ flex: 1, padding: 10, gap: 9, borderRadius: round.field, borderWidth: s.look === l.id ? 2 : 1, borderColor: s.look === l.id ? color.deep : color.pill, backgroundColor: color.white }}>
                <View style={{ height: 66, borderRadius: 10, overflow: 'hidden', backgroundColor: '#F2F6FD', borderWidth: 1, borderColor: color.line }}><View style={{ height: 40, backgroundColor: l.back, alignItems: 'center', justifyContent: 'center' }}><Mark size={24} stroke={l.line} /></View></View>
                <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}><View style={{ flex: 1 }}><Txt w="semi" size={15}>{l.title()}</Txt><Txt size={13} c={color.sub}>{l.sub()}</Txt></View><Radio on={s.look === l.id} /></View>
              </Tap>
            ))}
          </View>
        </View>
      </FormCard>
      <Group>
        <Row title={t('Hide amounts when the app opens')} right={<Switch label={t('Hide amounts when the app opens')} value={s.hide} onChange={(hide) => { hideAgain(); set({ hide }); save({ hide_amounts: hide }); }} />} />
        <Row title={t('Larger text')} right={<Switch label={t('Larger text')} value={s.larger} onChange={(larger) => set({ larger })} />} />
      </Group>
      <H>{t('Safety')}</H>
      <Group>
        {session.fingerCan() ? <Row icon="fingerprint" title={t('Open with fingerprint or face')} sub={user?.finger ? undefined : t('Your PIN is asked once more')} right={<Switch label={t('Open with fingerprint or face')} value={!!user?.finger} onChange={(on) => { if (on) go.to('Finger'); else void session.fingerOff(); }} />} /> : null}
        <Row icon="lock-keyhole" title={t('Change my PIN')} sub={t('6 digits')} onPress={() => go.to('PinChange')} />
        <Row icon="lock-keyhole" title={t('Change my password')} sub={t('For a new phone')} onPress={() => go.to('PasswordChange')} />
        <Row icon="smartphone" title={t('My phones')} sub={t('One phone at a time')} onPress={() => go.to('Phones')} />
      </Group>
      <Group><Row icon="info" title={t('About')} onPress={() => go.to('About')} /><Row icon="log-out" title={t('Sign out')} onPress={() => session.signOut()} /></Group>
    </Screen>
  );
}

export function PinChange() {
  const go = useGo();
  const [old, setOld] = useState('');
  if (old) return <TwicePin title={t('Choose a new PIN')} onBack={go.back} onDone={async (pin) => {
    try { await session.changeSecret('pin', old, pin); } catch (e) { if (codeOf(e) === 'pin_wrong') setTimeout(() => setOld(''), 0); return why(e); }
    await session.fingerOff();
    buzz('success');
    go.swap('Changed', { what: 'pin' });
  }} />;
  return <PinPage title={t('Enter your PIN now')} sub={t('Then you choose a new one.')} onBack={go.back} onFull={(p) => { setTimeout(() => setOld(p), 0); }} />;
}
/** The PIN is looked at once more before it goes into the safe part of the phone. */
export function Finger() {
  const go = useGo();
  return <PinPage title={t('Enter your PIN')} sub={t('After that your finger or your face opens the app.')} onBack={go.back} onFull={async (pin) => {
    try { await session.signIn(pin); } catch (e) { return why(e); }
    try { await session.fingerOn(pin, t('Open the app')); } catch { return t('Your phone did not allow it. Look at its settings for fingerprint or face.'); }
    buzz('success');
    go.back();
  }} />;
}
export function PasswordChange() {
  const go = useGo();
  const [f, setF] = useState({ now: '', next: '', again: '' });
  const w = useWork();
  const differ = !!f.again && f.next !== f.again;
  return (
    <Screen title={t('Change my password')} onBack={go.back}>
      <FormCard>
        <Field secret label={t('Current password')} value={f.now} onChange={(now) => setF({ ...f, now })} />
        <Field secret label={t('New password')} value={f.next} onChange={(next) => setF({ ...f, next })} hint={t('At least 8 characters')} />
        <Field secret label={t('Repeat new password')} value={f.again} onChange={(again) => setF({ ...f, again })} error={differ ? t('The two passwords are not the same.') : undefined} />
      </FormCard>
      {w.error ? <Note kind="bad">{w.error}</Note> : null}
      <Button label={w.busy ? t('One moment') : t('Change password')} disabled={!f.now || !f.next || f.next !== f.again || w.busy} onPress={() => w.run(async () => { await session.changeSecret('password', f.now, f.next); go.swap('Changed', { what: 'password' }); })} />
      <Button kind="plain" label={t('Forgot password?')} onPress={() => go.to('PasswordForgot')} />
    </Screen>
  );
}

const STATE: Record<string, () => string> = { started: () => t('On the way'), waiting: () => t('On the way'), active: () => t('Active'), blocked: () => t('Blocked'), removed: () => t('Removed'), refused: () => t('Refused') };
function usePhones() {
  const [list, setList] = useState<PhoneOfClient[]>();
  const w = useWork();
  useEffect(() => { void w.run(async () => setList(await session.phones())); }, []);
  return { list, w };
}
export function Phones() {
  const go = useGo();
  const { list, w } = usePhones();
  const row = (p: PhoneOfClient) => {
    const open = ['active', 'started', 'waiting'].includes(p.state);
    return <Row key={p.registration} icon={p.web ? 'lock-keyhole' : 'smartphone'} title={p.this ? t('This phone') : p.web ? t('Online banking') : p.model} sub={[p.this ? p.model : '', p.number, p.until ? t('until {when}', { when: dayText(p.until) }) : p.since ? t('since {when}', { when: dayText(p.since) }) : ''].filter(Boolean).join(', ')} chip={[p.state === 'active' ? 'good' : p.state === 'blocked' || p.state === 'refused' ? 'bad' : 'info', STATE[p.state]?.() ?? p.state]} right={null} onPress={open ? () => go.to('PhoneLost', { registration: p.registration }) : undefined} />;
  };
  return (
    <Screen title={t('My phones')} onBack={go.back}>
      {w.error ? <Note kind="bad">{w.error}</Note> : null}
      {list ? <Group>{list.map(row)}</Group> : w.error ? null : <P center>{t('One moment')}</P>}
      <P>{t('Only one phone can be used at a time. A new phone replaces this one.')}</P>
      <Note>{t('This phone is lost or stolen? Call us or go to a branch. We block it at once. Money can still come in.')}</Note>
    </Screen>
  );
}
/** Takes this phone out, or blocks another one. */
export function PhoneLost() {
  const go = useGo();
  const { registration } = useParams('PhoneLost');
  const { list, w } = usePhones();
  const [what, setWhat] = useState<'lost' | 'stolen' | 'sold'>('lost');
  const [asks, setAsks] = useState(false);
  const p = list?.find((x) => x.registration === registration);
  if (!p) return <Screen title={t('Phone')} onBack={go.back}>{w.error ? <Note kind="bad">{w.error}</Note> : <P center>{t('One moment')}</P>}</Screen>;
  if (asks) return <PinPage title={t('Enter your PIN')} sub={p.this ? t('To take this phone out.') : p.web ? t('To block online banking.') : t('To block the phone.')} onBack={() => setAsks(false)} onFull={async (pin) => {
    try { await session.stopPhone(p, p.this ? 'by_client' : what, pin); } catch (e) { return why(e); }
    showBanner(p.this ? t('This phone was taken out.') : p.web ? t('Online banking is blocked.') : t('The phone is blocked.'), '', 'smartphone');
    if (!p.this) go.back();
  }} />;
  return (
    <Screen title={p.this ? t('This phone') : p.web ? t('Online banking') : p.model} onBack={go.back}>
      <Pairs rows={[[t('Model'), p.model], [p.web ? t('Number of this access') : t('Number of the phone'), p.number], ...(p.web ? [] : [[t('Version of the app'), session.VERSION] as [string, string]]), [t('Since'), p.since ? dayText(p.since) : '']]} />
      {p.this ? <Note>{t('To use the app again on this phone, you prove once more who you are.')}</Note> : <><Note kind="warn">{t('Blocking works at once. Money can still come in, and you can still repay your loan.')}</Note><FormCard><Select need label={t('What happened')} value={what} onChange={setWhat} options={[{ id: 'lost', label: t('Lost') }, { id: 'stolen', label: t('Stolen') }, { id: 'sold', label: t('Sold') }]} /></FormCard></>}
      <Button kind="danger" label={p.this ? t('Sign out and remove') : p.web ? t('Block online banking') : t('Block this phone')} onPress={() => setAsks(true)} />
    </Screen>
  );
}
export function About() {
  const go = useGo();
  const s = useStore((x) => x);
  return (
    <Screen title={t('About')} onBack={go.back} deco="rosette" hero={<View style={{ alignItems: 'center', gap: 10 }}><Mark size={64} /><Txt w="display" size={27} c={color.white}>{s.start?.name ?? 'Binas Core'}</Txt></View>}>
      <Pairs rows={[[t('Version of the app'), session.VERSION], [t('Number of this phone'), s.number ?? '']]} />
      {s.start?.test ? <View style={{ flexDirection: 'row' }}><Chip tone="wait">{t('Test copy')}</Chip></View> : null}
      <P>{t('We never ask for your PIN, your password or a code. Not by phone, not by SMS and not in the app.')}</P>
    </Screen>
  );
}
