import React, { useEffect, useState } from 'react';
import { TextInput, View, useWindowDimensions } from 'react-native';
import { LANGUAGES, isLanguage, t, type LanguageId } from '@binas/languages';
import { Big, Button, Buttons, Card, Check, DarkPage, Field, FormCard, Group, Mark, Note, P, Pairs, Panel, PhotoBox, PinPad, Radio, Row, Screen, Seal, Steps, Tabs, Tap, TextLink, Txt, buzz, color, font, isLight } from '@binas/ui-mobile';
import type { ProofKind, Question, Try } from '../../data/server';
import * as session from '../../data/session';
import { getState, set, showBanner, useStore, userNow } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { takePhoto, type Photo } from '../photo';
import { codeOf, dayText, momentText, useWork, why } from '../say';
import { pageOf } from './way';

const Welcome = ({ title, sub }: { title: string; sub: string }) => {
  const name = useStore((s) => s.start?.name);
  return (
    <View style={{ gap: 26, paddingTop: 12, paddingBottom: 4 }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}><Mark size={28} /><Txt w="medium" size={15.5} c={color.white}>{name ?? 'Binas Core'}</Txt></View>
      <View style={{ gap: 6 }}><Txt w="display" size={32} c={color.white}>{title}</Txt><Txt size={15} c={color.onDark}>{sub}</Txt></View>
    </View>
  );
};
const Wrong = ({ children }: { children: string }) => (children ? <Note kind="bad">{children}</Note> : null);

/** The languages that the institution offers, and that this app has. */
export const useOffered = () => {
  const list = useStore((s) => s.start?.languages);
  const codes = list?.map((l) => l.code) ?? [];
  const offered = LANGUAGES.filter((l) => codes.includes(l.id));
  return offered.length ? offered : LANGUAGES;
};

export function Language() {
  const go = useGo();
  const { from } = useParams('Language');
  const id = useStore((s) => s.language);
  // The texts change at once, so that the client sees whether it is the right one.
  const choose = (next: LanguageId) => { if (isLanguage(next)) set({ language: next }); };
  const next = () => { set({ languageChosen: true }); if (from) go.back(); else go.start('Login'); };
  return (
    <Screen deco="rosette" hero={<Welcome title={t('Choose your language')} sub={t('The app and our messages use it. You can change it later in Settings.')} />}>
      <View style={{ gap: 10 }} accessibilityRole="radiogroup">
        {useOffered().map((l) => (
          <Tap key={l.id} onPress={() => choose(l.id)} role="radio" state={{ checked: id === l.id }} label={l.own} to={0.985} style={{ flexDirection: 'row', alignItems: 'center', minHeight: 60, borderRadius: 16, paddingHorizontal: 18, backgroundColor: color.white, borderWidth: id === l.id ? 1.5 : 1, borderColor: id === l.id ? isLight() ? color.deep : '#C8A25A' : '#DDE3F0' }}>
            <View style={{ flex: 1 }}><Txt w="semi" size={15.5}>{l.own}</Txt>{l.english ? <Txt size={13} c={color.sub}>{l.english}</Txt> : null}</View><Radio on={id === l.id} />
          </Tap>
        ))}
      </View>
      <Button label={t('Continue')} onPress={next} />
    </Screen>
  );
}

/** Goes to the page that the step of a way in asks for. */
const useOn = () => { const go = useGo(); return (way: Try) => go.start(pageOf(way)); };

export function Login() {
  const go = useGo();
  const on = useOn();
  const users = useStore((s) => s.users);
  const [name, setName] = useState('');
  const [word, setWord] = useState('');
  const [ok, setOk] = useState(false);
  const [tried, setTried] = useState(false);
  const w = useWork();
  const enter = () => { setTried(true); if (name.trim() && word && ok) void w.run(async () => on(await session.newPhone(name.trim().toLowerCase(), word))); };
  return (
    <Screen deco="rosette" hero={<Welcome title={t('Welcome')} sub={t('Your savings and loans, on your phone.')} />}>
      {users.length ? <Group>{users.map((u) => <Row key={u.client} icon="user" title={u.name || t('Somebody on this phone')} sub={t('Open with the PIN')} onPress={() => { set({ user: u.client }); go.start('Pin'); }} />)}</Group> : null}
      <Field label={t('Username')} value={name} onChange={setName} error={tried && !name.trim() ? t('Write your username.') : undefined} />
      <Field label={t('Password')} value={word} onChange={setWord} secret error={tried && !word ? t('Write your password.') : undefined} />
      <View><Check label={t('I agree that this phone is registered')} value={ok} onChange={setOk} />{tried && !ok ? <Txt size={13} w="medium" c={color.red}>{t('Please agree to go on.')}</Txt> : null}</View>
      <Wrong>{w.error}</Wrong>
      <Buttons>
        <Button label={w.busy ? t('One moment') : t('Sign in')} disabled={w.busy} onPress={enter} />
        <Button kind="plain" label={t('Create an access')} onPress={() => go.to('Register')} />
        <Button kind="plain" icon="languages" label={t('Language')} onPress={() => go.to('Language', { from: 'settings' })} />
      </Buttons>
      <P>{t('Your password is asked the first time on a phone. After that, your 6 digit PIN opens the app.')}</P>
      <Note>{t('For your safety we save the model of this phone and a number that we give it. We do not read your contacts, photos or messages.')}</Note>
      <P>{t('Forgot your password or your PIN on a new phone? Create a new access with your ID.')}</P>
    </Screen>
  );
}

const digits = (text: string) => text.replace(/\D/g, '').length;
export function Register() {
  const go = useGo();
  const on = useOn();
  const [f, setF] = useState({ account: '', first: '', last: '', mobile: '', email: '', user: '', word: '', again: '' });
  const [phone, setPhone] = useState(false);
  const [tried, setTried] = useState(false);
  const w = useWork();
  const up = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const user = f.user.trim().toLowerCase();
  const e = {
    account: digits(f.account) < 6 ? t('Write the account number, as it stands in your passbook.') : '', first: f.first.trim() ? '' : t('Write your first name.'), last: f.last.trim() ? '' : t('Write your last name.'),
    mobile: digits(f.mobile) < 9 ? t('Write your full phone number.') : '', user: /^[a-z0-9][a-z0-9._-]{3,39}$/.test(user) ? '' : t('A username has 4 to 40 small letters, digits, points or lines.'),
    word: f.word.length < 8 ? t('The password needs at least 8 characters.') : '', again: f.again !== f.word ? t('The two passwords are not the same.') : '',
  };
  const all = Object.values(e).every((x) => !x) && phone;
  const show = (k: keyof typeof e) => (tried && e[k]) || undefined;
  const send = () => {
    setTried(true);
    if (!all) { buzz('error'); return; }
    void w.run(
      async () => on(await session.join({ account: f.account.replace(/\s/g, ''), first_name: f.first.trim(), last_name: f.last.trim(), mobile: f.mobile.trim(), email: f.email.trim() || undefined, username: user, password: f.word })),
      (code) => { if (code === 'account_joint' || code === 'account_company') { go.to('NoApp'); return true; } },
    );
  };
  return (
    <Screen deco="rosette" onBack={go.back} hero={<Welcome title={t('Create your access')} sub={t('You need the account number from your passbook.')} />}>
      <Field need label={t('Account number')} value={f.account} onChange={up('account')} keys="number-pad" error={show('account')} />
      <Field need label={t('First name')} value={f.first} onChange={up('first')} caps="words" error={show('first')} />
      <Field need label={t('Last name')} value={f.last} onChange={up('last')} caps="words" error={show('last')} />
      <Field need label={t('Mobile number')} value={f.mobile} onChange={up('mobile')} keys="phone-pad" error={show('mobile')} hint={t('The one that your branch knows')} />
      <Field label={t('Email')} value={f.email} onChange={up('email')} keys="email-address" />
      <Field need label={t('Username')} value={f.user} onChange={up('user')} error={show('user')} />
      <Field need label={t('Password')} value={f.word} onChange={up('word')} secret error={show('word')} hint={t('At least 8 characters')} />
      <Field need label={t('Repeat password')} value={f.again} onChange={up('again')} secret error={show('again')} />
      <View><Check label={t('I agree that this phone is registered')} value={phone} onChange={setPhone} />{tried && !phone ? <Txt size={13} w="medium" c={color.red}>{t('Please agree to go on.')}</Txt> : null}</View>
      <Note>{t('For your safety we save the model of this phone and a number that we give it. We do not read your contacts, photos or messages.')}</Note>
      <Wrong>{w.error}</Wrong>
      <Buttons>
        <Button label={w.busy ? t('One moment') : t('Continue')} disabled={w.busy} onPress={send} />
        <Button kind="plain" label={t('I have an access')} onPress={go.back} />
      </Buttons>
      <P>{t('Only your own account works in the app.')}</P>
      <TextLink onPress={() => go.to('NoApp')}>{t('Joint or company account?')}</TextLink>
    </Screen>
  );
}
export function NoApp() {
  const go = useGo();
  return (
    <Screen title={t('Not for this account')} onBack={go.back}>
      <Note kind="warn">{t('An account with more than one owner, or of a company or group, cannot be used in the app. One person alone must not move money that belongs to several.')}</Note>
      <P>{t('You can use such an account at every branch. If you also have an account of your own, create your access with that one.')}</P>
      <Button label={t('Back')} onPress={go.back} />
    </Screen>
  );
}
export function Update() {
  const go = useGo();
  const w = useWork();
  return (
    <Screen title={t('Please update the app')}>
      <Note kind="warn">{t('This version of the app is too old. Please update it.')}</Note>
      <P>{t('The new version is in the store of your phone. Your money is safe.')}</P>
      <Wrong>{w.error}</Wrong>
      <Button label={t('Try again')} disabled={w.busy} onPress={() => w.run(async () => { if (!session.tooOld(await session.begin())) go.start(getState().user ? 'Pin' : 'Login'); })} />
    </Screen>
  );
}

/** Six digits from an SMS. */
export function CodeField({ value, onChange, error }: { value: string; onChange: (text: string) => void; error?: string }) {
  return (
    <View style={{ gap: 7 }}>
      <Txt size={13.5} w="semi">{t('Code from SMS')}</Txt>
      <TextInput value={value.replace(/(\d{3})(?=\d)/, '$1 ')} onChangeText={(x) => onChange(x.replace(/\D/g, '').slice(0, 6))} keyboardType="number-pad" placeholder="000 000" placeholderTextColor="#7D88A3" accessibilityLabel={t('Code from SMS')} maxLength={7} autoComplete="sms-otp"
        style={{ minHeight: 60, borderRadius: 16, borderWidth: error ? 2 : 1, borderColor: error ? color.red : color.field, backgroundColor: color.white, paddingHorizontal: 18, fontFamily: font.medium, fontSize: 25, letterSpacing: 5, color: color.ink }} />
      {error ? <Txt size={13} w="medium" c={color.red} accessibilityLiveRegion="polite">{error}</Txt> : null}
    </View>
  );
}
/** Gives up the way in, after a question of the server that has no good answer. */
const useLeave = () => { const go = useGo(); return () => { session.endWay(false); go.start(getState().user ? 'Pin' : 'Login'); }; };

const AGAIN = 45;
export function Code() {
  const on = useOn();
  const leave = useLeave();
  const way = useStore((s) => s.way);
  const [code, setCode] = useState('');
  const [left, setLeft] = useState(AGAIN);
  const w = useWork();
  useEffect(() => { const clock = setInterval(() => setLeft((x) => Math.max(0, x - 1)), 1000); return () => clearInterval(clock); }, []);
  const confirm = () => { if (code.length < 6) w.setError(t('Write all 6 digits.')); else void w.run(async () => on(await session.giveCode(code)), () => { setCode(''); }); };
  const again = () => w.run(async () => { await session.codeAgain(); setLeft(AGAIN); setCode(''); });
  return (
    <Screen deco="rosette" onBack={leave} hero={<Welcome title={t('Enter the code')} sub={t('We sent 6 digits by SMS to the mobile number that your branch knows.')} />}>
      <CodeField value={code} onChange={(x) => { setCode(x); w.setError(''); }} error={w.error} />
      <P>{left ? t('It works for 5 minutes. You can ask for a new one in {seconds} seconds.', { seconds: left }) : t('It works for 5 minutes. You can ask for a new one now.')}</P>
      {way?.test_code ? <Note>{t('This is a test copy. The code is {code}.', { code: way.test_code })}</Note> : null}
      <Buttons>
        <Button label={w.busy ? t('One moment') : t('Confirm')} disabled={w.busy} onPress={confirm} />
        <Button kind="plain" label={t('Send again')} disabled={left > 0 || w.busy} onPress={again} />
      </Buttons>
      <P>{t('Is it another number now? Only your branch can change it, with your ID.')}</P>
      <P size={13}>{t('Never give this code to anybody, also not to our staff.')}</P>
    </Screen>
  );
}

type PinPageProps = { title: string; sub: string; hint?: string; onFull: (p: string) => string | void | Promise<string | void>; onFinger?: () => void; onBack?: () => void; link?: [string, () => void]; other?: [string, () => void] };
export function PinPage({ title, sub, hint, onFull, onFinger, onBack, link, other }: PinPageProps) {
  const { height, width } = useWindowDimensions();
  const size = Math.min(78, (width - 110) / 3.4, (height - 330) / 5.6);
  const links = [link, other].filter((x): x is [string, () => void] => !!x);
  const Links = ({ c }: { c: string }) => <View style={{ flexDirection: 'row', justifyContent: 'center', flexWrap: 'wrap' }}>{links.map(([label, press]) => <Tap key={label} onPress={press} label={label} style={{ minHeight: 48, justifyContent: 'center', paddingHorizontal: 16 }}><Txt w="semi" size={15} c={c}>{label}</Txt></Tap>)}</View>;
  if (isLight()) return (
    <Screen onBack={onBack} hero={<Welcome title={title} sub={sub} />}>
      <View style={{ paddingTop: 12 }}><PinPad size={76} onFull={onFull} onFinger={onFinger} /></View>
      <Links c={color.deep} />
      {hint ? <Txt size={12.5} c={color.sub} center>{hint}</Txt> : null}
    </Screen>
  );
  return (
    <DarkPage onBack={onBack}>
      <View style={{ alignItems: 'center', gap: 8, paddingTop: 22 }}><Mark size={34} /><Txt w="display" size={30} c={color.white} center style={{ marginTop: 14 }}>{title}</Txt><Txt size={15} c={color.onDark} center>{sub}</Txt></View>
      <View style={{ flex: 1, justifyContent: 'center' }}><PinPad size={size} onFull={onFull} onFinger={onFinger} /></View>
      <Links c={color.gold} />
      {hint ? <Txt size={12.5} c={color.onDark} center>{hint}</Txt> : null}
    </DarkPage>
  );
}
/** Choose a PIN and write it once more. `onDone` gives back what is wrong with it. */
export function TwicePin({ onDone, title, onBack }: { onDone: (pin: string) => Promise<string | void>; title: string; onBack?: () => void }) {
  const [one, setOne] = useState('');
  return (
    <PinPage key={one ? 'again' : 'one'} title={one ? t('Write it once more') : title} sub={one ? t('The same 6 digits.') : t('Not your birth date, and not an easy row of numbers.')} onBack={one ? () => setOne('') : onBack} hint={t('Nobody can read your PIN, not even our staff.')}
      onFull={async (p) => {
        if (!one) { setTimeout(() => setOne(p), 0); return; }
        if (p !== one) return t('The two PINs are not the same.');
        const no = await onDone(p);
        if (!no) return;
        showBanner(no, '', 'alert-triangle');
        setTimeout(() => setOne(''), 0);
      }} />
  );
}
export function ChoosePin() {
  const go = useGo();
  const leave = useLeave();
  return <TwicePin title={t('Choose a 6 digit PIN')} onBack={leave} onDone={async (pin) => {
    try {
      const next = await session.givePin(pin);
      buzz('success');
      if (next.step === 'done') { await session.fingerOff(); session.endWay(true); go.swap('Changed', { what: 'pin' }); } else go.start(pageOf(next));
    } catch (e) {
      if (codeOf(e) === 'try_over') leave();
      return why(e);
    }
  }} />;
}
/** What a wrong PIN leads to. */
const locked = (e: unknown, go: ReturnType<typeof useGo>) => {
  const code = codeOf(e);
  if (code === 'pin_locked' || code === 'pin_must_change') { go.to('PinLocked', { often: code === 'pin_must_change' }); return; }
  return why(e);
};
/** On a new phone the PIN that the client has already. */
export function ProvePin() {
  const go = useGo();
  const leave = useLeave();
  return <PinPage title={t('Enter your PIN')} sub={t('The same PIN as on your old phone.')} onBack={leave} onFull={async (p) => {
    try { go.start(pageOf(await session.givePin(p))); } catch (e) {
      // The same phone, for example after somebody signed out: the PIN alone opens it.
      if (codeOf(e) === 'phone_same') { session.endWay(true); go.start('Pin'); return; }
      return locked(e, go);
    }
  }} />;
}
export function Pin() {
  const go = useGo();
  const user = useStore(userNow);
  const enter = async (pin: string) => {
    try { await session.signIn(pin); go.start('Main'); } catch (e) {
      if (['phone_unknown', 'phone_replaced', 'phone_no_access'].includes(codeOf(e))) { showBanner(why(e), '', 'smartphone'); go.start('Login'); return; }
      return locked(e, go);
    }
  };
  const finger = async () => {
    const pin = await session.fingerPin(t('Open the app'));
    const no = pin ? await enter(pin) : undefined;
    if (no) { await session.fingerOff(); showBanner(no, '', 'alert-triangle'); }
  };
  return <PinPage title={t('Enter your PIN')} sub={user?.name ? t('Hello {name}.', { name: user.name.split(' ')[0]! }) : t('6 digits')} link={[t('Forgot PIN?'), () => go.to('PinForgot')]} other={[t('Another person?'), () => go.to('Login')]} onFinger={user?.finger ? finger : undefined} onFull={enter} />;
}
export function PinLocked() {
  const go = useGo();
  const { often } = useParams('PinLocked');
  return (
    <Screen title={t('PIN is locked')} onBack={() => go.start(getState().way ? 'ProvePin' : 'Pin')}>
      <Card><Big value={often ? t('Locked 3 times') : t('5 wrong tries')}><Txt size={14.5} c={color.sub}>{often ? t('until you choose a new PIN') : t('for 30 minutes')}</Txt></Big><P center>{often ? t('Waiting does not open it any more. This stops a person who has your phone and tries many numbers. Your money is safe.') : t('Your money is safe. Money can still come in, and automatic loan payments still work.')}</P></Card>
      <Txt w="display" size={20}>{t('What you can do')}</Txt>
      <Group>
        {getState().user ? <Row icon="lock-keyhole" title={t('Choose a new PIN')} sub={t('With your password and a code by SMS')} onPress={() => go.to('PinForgot')} /> : null}
        {often ? null : <Row icon="rotate-ccw-clock" title={t('Try again later')} sub={t('The same PIN works again in 30 minutes')} onPress={() => go.start(getState().way ? 'ProvePin' : 'Pin')} />}
      </Group>
      <P>{t('It was not you? Go to a branch with your ID, or call us. We block this phone at once.')}</P>
    </Screen>
  );
}

/** One of the two secrets and the code by SMS are the two proofs. Who knows none of them joins again with the ID. */
export function PinForgot() {
  const go = useGo();
  const on = useOn();
  const [word, setWord] = useState('');
  const w = useWork();
  return (
    <Screen title={t('Forgot your PIN')} onBack={go.back}>
      <P>{t('Nobody can read your PIN, not even our staff. You choose a new one after two proofs: your password and a code by SMS.')}</P>
      <FormCard><Field need label={t('Password')} value={word} onChange={setWord} secret /></FormCard>
      <Wrong>{w.error}</Wrong>
      <Buttons><Button label={w.busy ? t('One moment') : t('Continue')} disabled={!word || w.busy} onPress={() => w.run(async () => on(await session.forgot('pin', word)))} /><Button kind="plain" label={t('I do not know my password either')} onPress={() => go.to('Register')} /></Buttons>
      <P>{t('For some days less money can leave in a day, as after a change of phone.')}</P>
    </Screen>
  );
}
export function PasswordForgot() {
  const go = useGo();
  const on = useOn();
  return <PinPage title={t('Enter your PIN')} sub={t('Then we send a code by SMS, and you choose a new password.')} onBack={go.back} onFull={async (p) => { try { on(await session.forgot('password', p)); } catch (e) { return locked(e, go); } }} />;
}
export function ChoosePassword() {
  const go = useGo();
  const leave = useLeave();
  const [f, setF] = useState({ word: '', again: '' });
  const w = useWork();
  const differ = !!f.again && f.again !== f.word;
  return (
    <Screen deco="rosette" onBack={leave} hero={<Welcome title={t('Choose a new password')} sub={t('Your PIN stays the same.')} />}>
      <Field need label={t('New password')} value={f.word} onChange={(word) => setF({ ...f, word })} secret hint={t('At least 8 characters')} />
      <Field need label={t('Repeat new password')} value={f.again} onChange={(again) => setF({ ...f, again })} secret error={differ ? t('The two passwords are not the same.') : undefined} />
      <Wrong>{w.error}</Wrong>
      <Button label={w.busy ? t('One moment') : t('Set new password')} disabled={!f.word || f.word !== f.again || w.busy} onPress={() => w.run(async () => { await session.givePassword(f.word); session.endWay(true); go.swap('Changed', { what: 'password' }); })} />
    </Screen>
  );
}
export function Changed() {
  const go = useGo();
  const pin = useParams('Changed').what === 'pin';
  const inside = useStore((s) => !!s.token);
  return (
    <Screen title={pin ? t('New PIN') : t('New password')}>
      <Card><View style={{ alignItems: 'center' }}><Seal /></View><Big value={t('Done')}><Txt size={14.5} c={color.sub} center>{pin ? t('your new PIN works now') : t('your new password works now')}</Txt></Big><P center>{t('We sent you a message. If it was not you, call us at once.')}</P></Card>
      <Button label={inside ? t('Go to home') : t('Open the app')} onPress={() => go.start(inside ? 'Main' : 'Pin')} />
    </Screen>
  );
}

const PROOF: Record<ProofKind, () => string> = { old_phone: () => t('Old phone'), papers: () => t('ID and face'), branch: () => t('Branch') };
/** A code and a PIN can be stolen, so there is one more proof. Another one can be chosen while the first one waits. */
export function Proof() {
  const go = useGo();
  const leave = useLeave();
  const way = useStore((s) => s.way);
  const wish = useParams('Proof').kind;
  const kinds = way?.proofs ?? [];
  const [kind, setKind] = useState<ProofKind>();
  const now = kind ?? (wish && kinds.includes(wish) ? wish : kinds[0]) ?? 'branch';
  const [photos, setPhotos] = useState<(Photo | null)[]>([null, null, null]);
  const w = useWork();
  const take = (n: number, name: string) => w.run(async () => {
    const got = await takePhoto(name, n === 2);
    if (got === 'denied') w.setError(t('The app may not use the camera. Allow it in the settings of your phone, or go to a branch.'));
    else if (got === 'large') w.setError(t('This picture is too large. Take it again.'));
    else if (got !== 'no') setPhotos((all) => all.map((p, i) => (i === n ? got : p)));
  });
  const send = () => w.run(async () => { await session.giveProof(now, now === 'papers' ? photos.filter((p): p is Photo => !!p) : undefined); go.start('Waiting'); });
  useEffect(() => { if (!way?.proofs) void w.run(session.lookAgain); }, []);
  return (
    <Screen title={way?.kind === 'join' ? t('Confirm who you are') : t('One more proof')} onBack={way?.step === 'waiting' ? () => go.start('Waiting') : leave}>
      <P>{way?.kind === 'join' ? t('We compare the pictures with what your branch has.') : t('A code and a PIN can be stolen. So we ask for one more proof.')}</P>
      <Panel id={now}>
        {kinds.length > 1 ? <Tabs value={now} onChange={setKind} items={kinds.map((k) => [k, PROOF[k]()])} /> : null}
        {now === 'old_phone' ? <Card style={{ gap: 6 }}><P>{t('Open the app on your old phone. It asks you there. Both phones show the same number.')}</P></Card> : null}
        {now === 'papers' ? <FormCard><PhotoBox label={t('Front of your ID')} done={!!photos[0]} onPress={() => take(0, 'front')} /><PhotoBox label={t('Back of your ID')} done={!!photos[1]} onPress={() => take(1, 'back')} /><PhotoBox label={t('Your face')} done={!!photos[2]} onPress={() => take(2, 'face')} /><P size={13}>{t('The pictures go straight to us. They do not stay on this phone.')}</P></FormCard> : null}
        {now === 'branch' ? <Card style={{ gap: 14 }}><P>{t('Bring your ID to any branch. Staff can open this phone for you.')}</P></Card> : null}
        <Wrong>{w.error}</Wrong>
        <Button label={w.busy ? t('One moment') : now === 'old_phone' ? t('Ask my old phone') : now === 'papers' ? t('Send') : t('I go to a branch')} disabled={w.busy || !way || (now === 'papers' && !photos.every(Boolean))} onPress={send} />
      </Panel>
    </Screen>
  );
}
const LOOK = 5_000;
export function Waiting() {
  const go = useGo();
  const leave = useLeave();
  const way = useStore((s) => s.way);
  const w = useWork();
  const step = way?.step;
  const look = () => w.run(session.lookAgain, (code) => { if (code === 'no_connection') return true; if (code === 'try_over') { leave(); return true; } });
  useEffect(() => {
    if (step !== 'waiting') return;
    const clock = setInterval(look, LOOK);
    return () => clearInterval(clock);
  }, [step]);
  if (!way) return null;
  if (step === 'done') return (
    <Screen deco="rosette" hero={<Welcome title={t('Ready')} sub={t('The app is open on this phone.')} />}>
      <Card><View style={{ alignItems: 'center' }}><Seal /></View><P center>{way.kind === 'join' ? t('You can see your accounts now.') : t('Your old phone is signed out now.')}</P><P center>{t('For some days less money can leave in a day. This protects you.')}</P></Card>
      <Button label={t('Open the app')} onPress={() => { session.endWay(true); go.start('Pin'); }} />
    </Screen>
  );
  if (step === 'refused') return (
    <Screen deco="rosette" hero={<Welcome title={t('This phone was not opened')} sub={t('We could not see that it is you.')} />}>
      <Note kind="warn">{t('Please go to a branch with your ID. Staff look at it together with you.')}</Note>
      <Button label={t('Start again')} onPress={leave} />
    </Screen>
  );
  const late = !!way.until && new Date(way.until).getTime() < Date.now();
  return (
    <Screen deco="rosette" hero={<Welcome title={way.proof === 'old_phone' ? t('Look at your old phone') : t('Thank you')} sub={way.visit ? t('We wait for you at a branch.') : way.proof === 'old_phone' ? t('Say yes there.') : t('We check your pictures now.')} />}>
      {way.proof === 'old_phone' && way.shown ? <Card style={{ gap: 6 }}><P center>{t('Both phones show this number:')}</P><Big value={String(way.shown)}>{way.until ? <Txt size={14} c={late ? color.red : color.sub}>{late ? t('The time is over. Ask again or choose another proof.') : t('until {when}', { when: momentText(way.until) })}</Txt> : null}</Big></Card> : (
        <Card><Steps rows={[[t('Mobile number proved'), momentText(way.asked)], way.visit ? [t('Visit at a branch'), t('Bring your ID'), true] : [t('ID and face'), t('We check them, most often within one working day'), true], [t('The app opens on this phone'), t('Waiting'), true]]} /></Card>
      )}
      <P>{t('You get an SMS when the app is ready. You can close it now.')}</P>
      <Wrong>{w.error}</Wrong>
      <Buttons>{late ? <Button label={t('Ask again')} onPress={() => go.to('Proof', { kind: 'old_phone' })} /> : null}{(way.proofs?.length ?? 0) > 1 ? <Button kind="plain" label={t('Choose another proof')} onPress={() => go.to('Proof')} /> : null}<Button kind="plain" label={t('Stop')} onPress={leave} /></Buttons>
    </Screen>
  );
}

/** On the phone in use: another phone wants to come in. */
export function AnotherPhone() {
  const go = useGo();
  const [q, setQ] = useState<Question | null>();
  const w = useWork();
  const home = () => go.start(getState().token ? 'Main' : 'Pin');
  const look = () => session.questions().then((list) => setQ(list[0] ?? null)).catch(() => {});
  useEffect(() => { void look(); const clock = setInterval(look, LOOK); return () => clearInterval(clock); }, []);
  const say = (yes: boolean) => w.run(async () => {
    await session.answer(q!, yes);
    showBanner(!yes ? q!.web ? t('Stopped. Online banking stays closed.') : t('Stopped. The other phone was not let in.') : q!.web ? t('Online banking is open. This phone goes on as before.') : t('Your new phone is open. This one is signed out.'), '', 'shield-check');
    if (yes && !q!.web) { session.lock(); go.start('Login'); } else home();
  });
  if (q === undefined) return <Screen title={t('Another phone')}><P center>{t('One moment')}</P></Screen>;
  if (!q) return <Screen title={t('Another phone')}><P center>{t('No other phone asks any more.')}</P><Button label={t('Continue')} onPress={home} /></Screen>;
  return (
    <Screen title={q.web ? t('Online banking') : t('Another phone')}>
      <Card style={{ gap: 12 }}><Txt w="display" size={60} center c={color.deep}>{String(q.shown)}</Txt><Txt w="semi" center>{q.web ? t('Somebody wants to open online banking for your accounts') : t('A new phone wants to use your account')}</Txt><P center>{q.web ? t('Say yes only when your computer shows the same number.') : t('Say yes only when your new phone shows the same number.')}</P></Card>
      <Pairs rows={[[t('Model'), q.model], [t('When'), momentText(q.asked_at)]]} />
      <Wrong>{w.error}</Wrong>
      <Buttons>
        {q.may_yes ? <Button label={t('Yes, it is me')} disabled={w.busy} onPress={() => say(true)} /> : <P>{q.web ? t('Online banking does not wait for your yes. If it is not you, stop it here.') : t('The new phone does not wait for your yes. If it is not yours, stop it here.')}</P>}
        <Button kind="danger" label={t('No, stop it')} disabled={w.busy} onPress={() => say(false)} />
      </Buttons>
      <P>{t('We never call you to ask for a yes. Who does it wants your money.')}</P>
    </Screen>
  );
}
/** The lower limit of a new phone, when there is one. */
export const lowerText = (most: string, until: string) => t('Until {day} at most {amount} can leave in a day, because this phone is new.', { day: dayText(until), amount: most });
