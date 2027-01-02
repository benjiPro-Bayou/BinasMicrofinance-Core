import React, { useState } from 'react';
import { TextInput, View } from 'react-native';
import { LANGUAGES, t, type LanguageId } from '@binas/languages';
import { Button, Buttons, Check, DarkPage, Field, Group, Mark, Note, P, PinPad, Row, Screen, Txt, color, font } from '@binas/ui-mobile';
import { easyPin } from '../data/seal';
import * as session from '../data/session';
import { set, useStore } from '../data/store';
import * as vault from '../data/vault';
import { useGo, useParams } from '../navigation/go';
import { Go, failed } from './parts';
import { useWork, why } from './say';

const Welcome = ({ title, sub }: { title: string; sub: string }) => (
  <View style={{ gap: 20, paddingTop: 12, paddingBottom: 4 }}>
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}><Mark size={28} /><Txt w="medium" size={15.5} c={color.white}>Binas Field</Txt></View>
    <View style={{ gap: 6 }}><Txt w="display" size={28} c={color.white}>{title}</Txt><Txt size={15} c={color.onDark}>{sub}</Txt></View>
  </View>
);
export function Language() {
  const go = useGo();
  const { from } = useParams('Language');
  const now = useStore((s) => s.language);
  const next = async () => { set({ languageChosen: true }); if (from) go.back(); else go.start(await vault.hasPin() ? 'Pin' : 'SignIn'); };
  return (
    <Screen hero={<Welcome title={t('Choose your language')} sub={t('You can change it later in Settings.')} />}>
      <Group>{LANGUAGES.map((l) => <Row key={l.id} letters={l.id.toUpperCase()} title={l.own} sub={l.english || undefined} chip={now === l.id ? ['good', t('Chosen')] : undefined} onPress={() => set({ language: l.id as LanguageId })} />)}</Group>
      <Button label={t('Continue')} onPress={() => void next()} />
    </Screen>
  );
}
export function SignIn() {
  const go = useGo();
  const { username, why: reason } = useStore((s) => s);
  const [name, setName] = useState(username);
  const [word, setWord] = useState('');
  const w = useWork();
  return (
    <Screen hero={<Welcome title={t('Sign in')} sub={t('With the same user as in the branch portal. This is needed once on each phone.')} />}>
      {reason ? <Note kind={reason === 'phone_blocked' ? 'bad' : 'warn'}>{why(reason)}</Note> : null}
      <Field label={t('User name')} value={name} onChange={setName} />
      <Field label={t('Password')} value={word} onChange={setWord} secret />
      {failed(w.error)}
      <Buttons>
        <Go label={t('Sign in')} busy={w.busy} off={!name.trim() || !word} onPress={() => void w.run(async () => go.start(await session.signIn(name.trim().toLowerCase(), word)))} />
        <Button kind="plain" icon="languages" label={t('Language')} onPress={() => go.to('Language', { from: 'settings' })} />
      </Buttons>
      <P>{t('You need a connection for this. After that your 6 digit PIN opens the app, also without one.')}</P>
    </Screen>
  );
}
export function Code() {
  const go = useGo();
  const step = useStore((s) => s.step);
  const [typed, setTyped] = useState('');
  const w = useWork();
  return (
    <Screen onBack={() => go.start('SignIn')} title={t('Code')}>
      <P>{step?.by === 'app' ? t('Write the code from your authenticator app.') : t('We sent an SMS with a code to {phone}.', { phone: step?.phone ?? '' })}</P>
      {step?.test_code ? <Note>{t('This is a test copy. The code is {code}.', { code: step.test_code })}</Note> : null}
      <TextInput value={typed} onChangeText={(v) => setTyped(v.replace(/\D/g, '').slice(0, 6))} keyboardType="number-pad" autoComplete="one-time-code" textContentType="oneTimeCode" accessibilityLabel={t('Code')} style={{ height: 60, borderRadius: 14, borderWidth: 1, borderColor: color.field, backgroundColor: color.white, fontFamily: font.semi, fontSize: 26, letterSpacing: 10, textAlign: 'center', color: color.ink }} />
      {failed(w.error)}
      <Buttons>
        <Go label={t('Continue')} busy={w.busy} off={typed.length < 6} onPress={() => void w.run(async () => go.start(await session.code(typed)))} />
        {step?.by === 'sms' ? <Button kind="plain" label={t('Send a new code')} onPress={() => void w.run(session.codeAgain)} /> : null}
      </Buttons>
    </Screen>
  );
}
export function Setup() {
  const go = useGo();
  return <Screen onBack={() => go.start('SignIn')} title={t('One step first')}><Note kind="warn">{t('Your access is not complete. Sign in to the branch portal once and do what it asks for, such as a password of your own. Then come back.')}</Note></Screen>;
}
export function Waiting() {
  const go = useGo();
  const phone = useStore((s) => s.phone);
  const w = useWork();
  const [asked, setAsked] = useState(false);
  return (
    <Screen hero={<Welcome title={t('The office looks at this phone')} sub={t('Somebody at the office lets this phone in. Tell them the number.')} />}>
      <Group><Row icon="smartphone" title={t('Number of this phone')} value={`F${phone?.number ?? ''}`} /></Group>
      {asked && !w.busy && !w.error ? <Note kind="warn">{t('The office has not let this phone in yet.')}</Note> : null}
      {failed(w.error)}
      <Buttons>
        <Go label={t('Look again')} busy={w.busy} onPress={() => { setAsked(true); void w.run(async () => { const next = await session.allowed(); if (next !== 'Waiting') go.start(next); }); }} />
        <Button kind="plain" label={t('Sign in again')} onPress={() => go.start('SignIn')} />
      </Buttons>
    </Screen>
  );
}
const Head = ({ title, sub }: { title: string; sub: string }) => <View style={{ alignItems: 'center', gap: 8, paddingTop: 34, paddingBottom: 26 }}><Mark size={40} /><Txt w="display" size={26} c={color.white} center>{title}</Txt><Txt size={15} c={color.onDark} center>{sub}</Txt></View>;
/** Twice the same PIN, that is not easy to guess. */
function Choose({ done, onBack }: { done: (pin: string) => Promise<void>; onBack?: () => void }) {
  const [first, setFirst] = useState('');
  const full = async (pin: string) => {
    if (!first) { if (easyPin(pin)) return t('This PIN is too easy to guess. Choose another one.'); setFirst(pin); return; }
    if (pin !== first) { setFirst(''); return t('The two PINs are not the same. Begin again.'); }
    try { await done(pin); } catch (e) { return why(e); }
  };
  return <DarkPage onBack={onBack}><Head title={first ? t('The same PIN again') : t('Choose a PIN')} sub={t('6 digits that only you know. It opens the app and the data on this phone.')} /><PinPad key={first ? 'again' : 'first'} onFull={full} /></DarkPage>;
}
export function ChoosePin() {
  const go = useGo();
  return <Choose done={async (pin) => { await session.choosePin(pin); go.start('Main'); }} />;
}
export function Pin() {
  const go = useGo();
  const name = useStore((s) => s.username);
  return (
    <DarkPage>
      <Head title={t('Enter your PIN')} sub={name} />
      <PinPad onFull={async (pin) => {
        const left = await session.unlock(pin);
        if (left === null) { go.start('Main'); return; }
        if (left === 0) { set({ why: 'password_again' }); go.start('SignIn'); return; }
        return t('This PIN is wrong. Tries left: {n}.', { n: left });
      }} />
    </DarkPage>
  );
}
export function PinChange() {
  const go = useGo();
  const [known, setKnown] = useState(false);
  if (known) return <Choose onBack={go.back} done={async (pin) => { await vault.setPin(pin); go.back(); }} />;
  return (
    <DarkPage onBack={go.back}>
      <Head title={t('Your PIN now')} sub={t('Then you choose a new one.')} />
      <PinPad onFull={async (pin) => { const left = await vault.openWith(pin); if (left === null) { setKnown(true); return; } if (left === 0) { session.lock('password_again'); return; } return t('This PIN is wrong. Tries left: {n}.', { n: left }); }} />
    </DarkPage>
  );
}
export function Settings() {
  const go = useGo();
  const { larger, phone, own, me, language } = useStore((s) => s);
  const [sure, setSure] = useState(false);
  return (
    <Screen title={t('Settings')} onBack={go.back}>
      <Group>
        <Row icon="languages" title={t('Language')} sub={LANGUAGES.find((l) => l.id === language)?.own} onPress={() => go.to('Language', { from: 'settings' })} />
        <Row icon="lock-keyhole" title={t('Change the PIN')} onPress={() => go.to('PinChange')} />
        <Row icon="info" title={t('About this app')} onPress={() => go.to('About')} />
      </Group>
      <Check label={t('Larger text')} value={larger} onChange={(v) => set({ larger: v })} />
      <P>{t('The app locks after {n} minutes without a touch. The office decides that.', { n: own?.rule.lock_minutes ?? 5 })}</P>
      <Group><Row icon="user" title={me?.name ?? ''} sub={me?.office.name} /><Row icon="smartphone" title={t('Number of this phone')} value={`F${phone?.number ?? ''}`} /></Group>
      {sure ? <Note kind="warn">{t('The PIN goes. What you wrote stays on this phone, and you need your password and a code to open it again.')}</Note> : null}
      <Buttons>
        <Button kind="plain" icon="lock-keyhole" label={t('Lock now')} onPress={() => session.lock()} />
        <Button kind="danger" icon="log-out" label={sure ? t('Yes, sign out') : t('Sign out')} onPress={() => (sure ? void session.signOut() : setSure(true))} />
      </Buttons>
    </Screen>
  );
}
export function About() {
  const go = useGo();
  const rule = useStore((s) => s.own?.rule);
  return (
    <Screen title={t('About this app')} onBack={go.back}>
      <Group><Row icon="info" title="Binas Field" value={session.VERSION} /></Group>
      <P>{t('All data on this phone is encrypted. Your PIN opens it. After 5 wrong tries you need your password and a code.')}</P>
      {rule ? <P>{t('When the office blocks this phone, its data is erased at the next connection. Without a connection you can take cash for {n} hours.', { n: rule.offline_hours })}</P> : null}
      <P>{t('This app does not follow where you are.')}</P>
    </Screen>
  );
}
