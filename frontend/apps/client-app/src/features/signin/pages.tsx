import React, { useEffect, useState } from 'react';
import { TextInput, View, useWindowDimensions } from 'react-native';
import { money } from '@binas/format';
import { LANGUAGES, language } from '@binas/languages';
import { Big, Button, Buttons, Card, Check, Chip, DarkPage, Field, FormCard, Group, Mark, Note, P, Panel, PinPad, Radio, Row, SampleFile, Screen, Seal, Select, StepPills, Steps, Tabs, Tap, TextLink, Txt, buzz, color, font, isLight } from '@binas/ui-mobile';
import { CLIENT } from '../../data/client';
import { PHONE } from '../../data/sample';
import { isEasyPin } from '../../data/rules';
import { getState, hideAgain, now, pin, set, useStore } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { askFinger, checkPin, pinHint } from '../payments/PaySheets';

const Welcome = ({ title, sub }: { title: string; sub: string }) => (
  <View style={{ gap: 26, paddingTop: 12, paddingBottom: 4 }}>
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}><Mark size={28} /><Txt w="medium" size={15.5} c={color.white}>Binas Core</Txt></View>
    <View style={{ gap: 6 }}><Txt w="display" size={32} c={color.white}>{title}</Txt><Txt size={15} c={color.onDark}>{sub}</Txt></View>
  </View>
);

export function Language() {
  const go = useGo();
  const { from } = useParams('Language');
  const [id, setId] = useState(useStore((s) => s.language));
  const next = () => { set({ language: id, languageChosen: true }); if (from) go.back(); else go.start('Login'); };
  return (
    <Screen deco="rosette" hero={<Welcome title="Choose your language" sub="The app and our messages use it. You can change it later in Settings." />}>
      <View style={{ gap: 10 }} accessibilityRole="radiogroup">
        {LANGUAGES.map((l) => (
          <Tap key={l.id} onPress={() => setId(l.id)} role="radio" state={{ selected: id === l.id }} label={l.english || l.own} to={0.985} style={{ flexDirection: 'row', alignItems: 'center', minHeight: 60, borderRadius: 16, paddingHorizontal: 18, backgroundColor: color.white, borderWidth: id === l.id ? 1.5 : 1, borderColor: id === l.id ? isLight() ? color.deep : '#C8A25A' : '#DDE3F0' }}>
            <View style={{ flex: 1 }}><Txt w="semi" size={15.5}>{l.own}</Txt>{l.english ? <Txt size={13} c={color.sub}>{l.english}</Txt> : null}</View><Radio on={id === l.id} />
          </Tap>
        ))}
      </View>
      {language(id).ready ? null : <Note>{`The ${language(id).english} texts are not written yet. In this preview the app stays in English.`}</Note>}
      <Button label="Continue" onPress={next} />
    </Screen>
  );
}

export function Login() {
  const go = useGo();
  const [user, setUser] = useState(CLIENT.user);
  const [word, setWord] = useState('sample-only');
  const [tried, setTried] = useState(false);
  const bad = tried && (!user || !word);
  return (
    <Screen deco="rosette" hero={<Welcome title="Welcome" sub="Your savings and loans, on your phone." />}>
      <Field label="Username" value={user} onChange={setUser} error={bad && !user ? 'Write your username.' : undefined} />
      <Field label="Password" value={word} onChange={setWord} secret error={bad && !word ? 'Write your password.' : undefined} />
      <Buttons>
        <Button label="Sign in" onPress={() => { setTried(true); if (user && word) { set({ signedUp: true }); go.to('Pin'); } }} />
        <Button kind="plain" label="Create an account" onPress={() => go.to('Register')} />
        <Button kind="plain" label="Forgot password?" onPress={() => go.to('Recover')} />
        <Button kind="plain" icon="languages" label="Language" onPress={() => go.to('Language')} />
      </Buttons>
      <P>Your password is asked the first time on a phone. After that, your 6 digit PIN opens the app.</P>
      <TextLink onPress={() => go.to('NewPhone')}>Another phone than before? See what it asks</TextLink>
      <Note>This is a preview with sample data. Please do not type a password that you really use.</Note>
    </Screen>
  );
}

export function Register() {
  const go = useGo();
  const [f, setF] = useState({ account: '', first: '', last: '', mobile: '', email: '', user: '', word: '', again: '' });
  const [terms, setTerms] = useState(false);
  const [phone, setPhone] = useState(false);
  const [tried, setTried] = useState(false);
  const up = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const digits = (t: string) => t.replace(/\D/g, '').length;
  const e = {
    account: digits(f.account) < 6 ? 'Write the account number, for example 000000812.' : '', first: f.first.trim() ? '' : 'Write your first name.', last: f.last.trim() ? '' : 'Write your last name.',
    mobile: digits(f.mobile) < 9 ? 'Write your full phone number.' : '', user: f.user.length < 4 ? 'At least 4 letters.' : '', word: f.word.length < 8 ? 'At least 8 characters.' : '', again: f.again !== f.word ? 'The two passwords are not the same.' : '',
  };
  const all = Object.values(e).every((x) => !x) && terms && phone;
  const show = (k: keyof typeof e) => (tried && e[k]) || undefined;
  return (
    <Screen deco="rosette" title="" onBack={go.back} hero={<Welcome title="Create your account" sub="You need the account number from your passbook." />}>
      <Field need label="Account number" value={f.account} onChange={up('account')} keys="number-pad" error={show('account')} />
      <Field need label="First name" value={f.first} onChange={up('first')} caps="words" error={show('first')} />
      <Field need label="Last name" value={f.last} onChange={up('last')} caps="words" error={show('last')} />
      <Field need label="Mobile number" value={f.mobile} onChange={up('mobile')} keys="phone-pad" error={show('mobile')} />
      <Field label="Email" value={f.email} onChange={up('email')} keys="email-address" />
      <Field need label="Username" value={f.user} onChange={up('user')} error={show('user')} />
      <Field need label="Password" value={f.word} onChange={up('word')} secret error={show('word')} hint="At least 8 characters" />
      <Field need label="Repeat password" value={f.again} onChange={up('again')} secret error={show('again')} />
      <View><Check label="I accept the terms" value={terms} onChange={setTerms} /><Check label="I agree that this phone is registered" value={phone} onChange={setPhone} />{tried && !(terms && phone) ? <Txt size={13} w="medium" c={color.red}>Please agree to both to go on.</Txt> : null}</View>
      <Note>For your safety we save the model of this phone and a number that we give it. We do not read your contacts, photos or messages.</Note>
      <Buttons>
        <Button label="Continue" onPress={() => { setTried(true); if (!all) { buzz('error'); return; } set({ name: `${f.first.trim()} ${f.last.trim()}` }); go.to('Otp', { next: 'SetPin' }); }} />
        <Button kind="plain" label="I have an account" onPress={go.back} />
        <Button kind="plain" label="Preview: fill in a sample" onPress={() => { setF({ account: '000000812', first: CLIENT.first, last: CLIENT.last, mobile: '0911 000 247', email: '', user: CLIENT.user, word: 'sample-only', again: 'sample-only' }); setTerms(true); setPhone(true); }} />
      </Buttons>
      <P>Only your own account works in the app.</P>
      <TextLink onPress={() => go.to('NoApp')}>Joint or company account?</TextLink>
    </Screen>
  );
}

/** Six digits from an SMS. 000000 shows a wrong code. */
function CodeField({ value, onChange, error }: { value: string; onChange: (t: string) => void; error?: string }) {
  return (
    <View style={{ gap: 7 }}>
      <Txt size={13.5} w="semi">Code from SMS</Txt>
      <TextInput value={value.replace(/(\d{3})(?=\d)/, '$1 ')} onChangeText={(t) => onChange(t.replace(/\D/g, '').slice(0, 6))} keyboardType="number-pad" placeholder="000 000" placeholderTextColor="#A3ACC4" accessibilityLabel="Code from SMS" maxLength={7} autoComplete="sms-otp"
        style={{ minHeight: 60, borderRadius: 16, borderWidth: error ? 2 : 1, borderColor: error ? color.red : color.field, backgroundColor: color.white, paddingHorizontal: 18, fontFamily: font.medium, fontSize: 25, letterSpacing: 5, color: color.ink }} />
      {error ? <Txt size={13} w="medium" c={color.red}>{error}</Txt> : null}
    </View>
  );
}
function useCode(onGood: () => void) {
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const [left, setLeft] = useState(42);
  useEffect(() => { const t = setInterval(() => setLeft((x) => Math.max(0, x - 1)), 1000); return () => clearInterval(t); }, []);
  const confirm = () => {
    if (code.length < 6) setError('Write all 6 digits.');
    else if (code === '000000') { setError('This code is wrong. Look at the last SMS.'); setCode(''); buzz('error'); } else onGood();
  };
  const again = () => { setLeft(42); setCode(''); setError(''); };
  return { code, setCode: (t: string) => { setCode(t); setError(''); }, error, left, confirm, again };
}
export function Otp() {
  const go = useGo();
  const { next } = useParams('Otp');
  const c = useCode(() => go.swap(next));
  return (
    <Screen deco="rosette" title="" onBack={go.back} hero={<Welcome title="Enter the code" sub={`We sent 6 digits by SMS to ${PHONE}.`} />}>
      <CodeField value={c.code} onChange={c.setCode} error={c.error} />
      <P>{c.left ? `It works for 5 minutes. You can ask for a new one in 0:${String(c.left).padStart(2, '0')}.` : 'It works for 5 minutes. You can ask for a new one now.'}</P>
      <Buttons>
        <Button label="Confirm" onPress={c.confirm} />
        <Button kind="plain" label="Send again" disabled={c.left > 0} onPress={c.again} />
        <Button kind="plain" label={next === 'SetPin' ? 'Change the number' : 'I have another number now'} onPress={next === 'SetPin' ? go.back : () => go.to('Help')} />
      </Buttons>
      <P size={13}>Preview: no SMS is sent. Any 6 digits work, 000000 shows a wrong code.</P>
    </Screen>
  );
}

function PinPage({ title, sub, hint, onFull, onFinger, onBack, forgot }: { title: string; sub: string; hint: string; onFull: (p: string) => string | void; onFinger?: () => void; onBack?: () => void; forgot?: boolean }) {
  const go = useGo();
  const { height, width } = useWindowDimensions();
  const size = Math.min(78, (width - 110) / 3.4, (height - 330) / 5.6);
  if (isLight()) return (
    <Screen onBack={onBack} hero={<Welcome title={title} sub={sub} />}>
      <View style={{ paddingTop: 12 }}><PinPad size={76} onFull={onFull} onFinger={onFinger} /></View>
      {forgot ? <Tap onPress={() => go.to('PinForgot')} style={{ alignSelf: 'center', minHeight: 48, justifyContent: 'center', paddingHorizontal: 20 }}><Txt w="semi" size={15} c={color.deep}>Forgot PIN?</Txt></Tap> : null}
      <Txt size={12.5} c={color.sub} center>{hint}</Txt>
    </Screen>
  );
  return (
    <DarkPage onBack={onBack}>
      <View style={{ alignItems: 'center', gap: 8, paddingTop: 22 }}><Mark size={34} /><Txt w="display" size={30} c={color.white} center style={{ marginTop: 14 }}>{title}</Txt><Txt size={15} c={color.onDark} center>{sub}</Txt></View>
      <View style={{ flex: 1, justifyContent: 'center' }}><PinPad size={size} onFull={onFull} onFinger={onFinger} /></View>
      {forgot ? <Tap onPress={() => go.to('PinForgot')} style={{ alignSelf: 'center', minHeight: 48, justifyContent: 'center', paddingHorizontal: 20 }}><Txt w="semi" size={15} c={color.gold}>Forgot PIN?</Txt></Tap> : null}
      <Txt size={12.5} c={color.onDark} center>{hint}</Txt>
    </DarkPage>
  );
}
/** Choose a PIN and write it once more. */
function ChoosePin({ onDone, title = 'Choose a 6 digit PIN', sub, onBack }: { onDone: () => void; title?: string; sub: string; onBack?: () => void }) {
  const [one, setOne] = useState('');
  return (
    <PinPage key={one ? 'again' : 'one'} title={one ? 'Write it once more' : title} sub={one ? 'The same 6 digits.' : sub} onBack={one ? () => setOne('') : onBack} hint="Easy ones like 123456 or 111111 are refused."
      onFull={(p) => {
        if (!one) { if (isEasyPin(p)) return 'This PIN is too easy to guess. Choose another one.'; setOne(p); return; }
        if (p !== one) return 'The two PINs are not the same.';
        pin.choose(p);
        buzz('success');
        onDone();
      }} />
  );
}
export function Pin() {
  const go = useGo();
  const first = useStore((s) => s.name).split(' ')[0];
  const finger = useStore((s) => s.settings.finger);
  const open = () => { hideAgain(); set({ signedUp: true }); go.main(); };
  const useFinger = async () => { if (await askFinger('Open Binas Core')) open(); };
  return <PinPage title="Enter your PIN" sub={`Hello ${first}.`} hint={pinHint()} forgot onFinger={finger ? useFinger : undefined} onFull={(p) => checkPin(p, () => go.to('PinLocked')) || void open()} />;
}
export function SetPin() { const go = useGo(); return <ChoosePin sub="You use it to open the app and to pay." onDone={() => go.swap('UploadId')} />; }
export function PinNew() { const go = useGo(); return <ChoosePin sub="Not your birth date, and not an easy row of numbers." onBack={go.back} onDone={() => go.swap('PinDone')} />; }
export function NewPin() { const go = useGo(); return <PinPage title="Enter your PIN" sub="The same PIN as on your old phone." hint={pinHint()} forgot onBack={go.back} onFull={(p) => checkPin(p, () => go.to('PinLocked')) || void go.swap('NewProof')} />; }
export function PinChange() {
  const go = useGo();
  const [known, setKnown] = useState(false);
  if (known) return <ChoosePin title="Choose a new PIN" sub="Not your birth date, and not an easy row of numbers." onBack={go.back} onDone={() => go.swap('PinDone')} />;
  return <PinPage title="Enter your PIN now" sub="Then you choose a new one." hint={pinHint()} forgot onBack={go.back} onFull={(p) => checkPin(p, () => go.to('PinLocked')) || void setTimeout(() => setKnown(true), 0)} />;
}

export function PinDone() {
  const go = useGo();
  const inside = useStore((s) => s.signedUp);
  return (
    <Screen title="New PIN">
      <Card><View style={{ alignItems: 'center' }}><Seal /></View><Big value="Done"><View style={{ flexDirection: 'row', gap: 8 }}><Chip tone="good">Success</Chip><Txt size={14.5} c={color.sub}>your new PIN works now</Txt></View></Big><P center>{`Use it to open the app and to approve payments. We sent an SMS to ${PHONE}. If it was not you, call us at once.`}</P></Card>
      <Buttons><Button label={inside ? 'Go to home' : 'Open the app'} onPress={() => (inside ? go.main() : go.start('Pin'))} /><Button kind="plain" label="Back to settings" onPress={() => go.fresh('Settings', { tab: 'safe' })} /></Buttons>
    </Screen>
  );
}
const PROOFS = [{ id: 'kebele', label: 'Kebele ID' }, { id: 'passport', label: 'Passport' }];
function IdProof({ onReady }: { onReady: (ok: boolean) => void }) {
  const [type, setType] = useState('kebele');
  const [a, setA] = useState(false);
  const [b, setB] = useState(false);
  useEffect(() => onReady(a && b), [a, b]);
  return <FormCard><Select label="ID type" value={type} options={PROOFS} onChange={setType} /><SampleFile label="Photo of the ID" value={a} onChange={setA} /><SampleFile label="Photo of your face" value={b} onChange={setB} /></FormCard>;
}
export function PinForgot() {
  const go = useGo();
  const [step, setStep] = useState(0);
  const [ready, setReady] = useState(false);
  const c = useCode(() => setStep(1));
  return (
    <Screen title="Forgot your PIN" onBack={step ? () => setStep(0) : go.back}>
      <P>Nobody can read your PIN, not even our staff. You choose a new one after two proofs.</P>
      <StepPills names={['Code by SMS', 'ID and face']} at={step} />
      {step === 0 ? (
        <Panel id="code"><CodeField value={c.code} onChange={c.setCode} error={c.error} /><P>{`Sent to ${PHONE}. It works for 5 minutes.`}</P><Buttons><Button label="Go on" onPress={c.confirm} /><Button kind="plain" label="Send again" onPress={c.again} /></Buttons><P size={13}>Preview: any 6 digits work. 000000 shows a wrong code.</P></Panel>
      ) : (
        <Panel id="id"><IdProof onReady={setReady} /><Buttons><Button label="Send" disabled={!ready} onPress={() => go.swap('PinNew')} /><Button kind="plain" label="Do it at a branch" onPress={() => go.to('Branches')} /></Buttons><P>For three days you can send less in a day, as after a change of phone.</P></Panel>
      )}
    </Screen>
  );
}
export function PinLocked() {
  const go = useGo();
  const [tab, setTab] = useState<'one' | 'three'>('one');
  return (
    <Screen title="PIN is locked" onBack={() => go.start('Pin')}>
      <Tabs value={tab} onChange={setTab} items={[['one', 'First time'], ['three', 'Third time in a row']]} />
      <Panel id={tab}>
        <Card><Big value={tab === 'one' ? '5 wrong tries' : 'Locked 3 times'}><View style={{ flexDirection: 'row', gap: 8 }}><Chip tone="bad">Locked</Chip><Txt size={14.5} c={color.sub}>{tab === 'one' ? 'for your safety' : 'until you choose a new PIN'}</Txt></View></Big><P center>{tab === 'one' ? 'Your money is safe. Money can still come in, and automatic loan payments still work.' : 'Waiting does not open it any more. This stops a person who has your phone and tries many numbers. Your money is safe.'}</P></Card>
        <Txt w="display" size={20}>What you can do</Txt>
        <Group>
          <Row icon="lock-keyhole" title={tab === 'one' ? 'I forgot my PIN' : 'Choose a new PIN'} sub="Choose a new one with two proofs" onPress={() => go.to('PinForgot')} />
          {tab === 'one' ? <Row icon="rotate-ccw-clock" title="Try again later" sub="The same PIN works again in 30 minutes" onPress={() => go.start('Pin')} /> : null}
          <Row icon="alert-triangle" title="It was not me" sub="Block this phone now" onPress={() => go.to('Phone', { tab: 'lost' })} />
          <Row icon="map-pin" title="Go to a branch" sub="Bring your ID" onPress={() => go.to('Branches')} />
        </Group>
      </Panel>
      <P size={13}>We also sent you an SMS about this. Preview: here you can try again at once.</P>
    </Screen>
  );
}

export function UploadId() {
  const go = useGo();
  const [type, setType] = useState('kebele');
  const [f, setF] = useState([false, false, false]);
  const one = (i: number) => (v: boolean) => setF(f.map((x, k) => (k === i ? v : x)));
  return (
    <Screen deco="rosette" hero={<Welcome title="Confirm who you are" sub="Take clear pictures of your ID." />}>
      <Select label="ID type" value={type} options={PROOFS} onChange={setType} />
      <SampleFile label="Front" value={f[0]!} onChange={one(0)} /><SampleFile label="Back" value={f[1]!} onChange={one(1)} /><SampleFile label="Your photo" value={f[2]!} onChange={one(2)} />
      <Buttons><Button label="Send" disabled={!f.every(Boolean)} onPress={() => go.swap('Checking')} /><Button kind="plain" label="Later" onPress={() => go.swap('Checking')} /></Buttons>
      <P>Without your ID you can look around, but you cannot send money.</P>
      <P size={13}>Preview: the app does not open your camera or your photos.</P>
    </Screen>
  );
}
export function Checking() {
  const go = useGo();
  const first = getState().name.split(' ')[0];
  const [tab, setTab] = useState<'check' | 'ready' | 'more'>('check');
  const [at] = useState(now);
  return (
    <Screen deco="rosette" hero={<Welcome title={`Thank you, ${first}`} sub="We check your papers now." />}>
      <Tabs value={tab} onChange={setTab} items={[['check', 'Checking'], ['ready', 'Ready'], ['more', 'More needed']]} />
      <Panel id={tab}>
        {tab === 'check' ? <><Card><Steps rows={[['Phone number proved', `Today, ${at}`], ['PIN chosen', `Today, ${at}`], ['ID and photo', 'We check them, most often within one working day'], ['Your branch opens the access', 'Waiting']]} /></Card><P>You get an SMS when the app is ready. You can close it now.</P><Buttons><Button label="Preview: show when it is ready" onPress={() => setTab('ready')} /><Button kind="plain" label="Back to sign in" onPress={() => go.start('Login')} /></Buttons></> : null}
        {tab === 'ready' ? <><Card><View style={{ alignItems: 'center' }}><Seal /></View><Big value="Ready"><Txt size={14.5} c={color.sub} center>your account is open in the app</Txt></Big><P center>You can see your accounts and pay now.</P></Card><Button label="Open the app" onPress={() => go.start('Pin')} /></> : null}
        {tab === 'more' ? <><Note kind="warn">The photo of your ID is not clear. Take it again in good light, or bring the ID to a branch.</Note><Buttons><Button label="Take it again" onPress={() => go.swap('UploadId')} /><Button kind="plain" icon="map-pin" label="Find a branch" onPress={() => go.to('Branches')} /></Buttons></> : null}
      </Panel>
      <P size={13}>Samples of the three possible answers.</P>
    </Screen>
  );
}
export function Recover() {
  const go = useGo();
  const [f, setF] = useState({ user: '', code: '', word: '', again: '' });
  const [proof, setProof] = useState('pin');
  const [tried, setTried] = useState(false);
  const up = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const e = { user: f.user ? '' : 'Write your username or number.', code: f.code.length === 6 ? '' : 'Write all 6 digits.', word: f.word.length < 8 ? 'At least 8 characters.' : '', again: f.again === f.word ? '' : 'The two passwords are not the same.' };
  const show = (k: keyof typeof e) => (tried && e[k]) || undefined;
  return (
    <Screen deco="rosette" title="" onBack={go.back} hero={<Welcome title="Reset your password" sub="We send a code by SMS to the phone number we know, and ask for one more proof." />}>
      <Field need label="Username or mobile number" value={f.user} onChange={up('user')} error={show('user')} />
      <Field need label="Code from SMS" value={f.code} onChange={up('code')} keys="number-pad" max={6} hint="6 digits, valid for 5 minutes" error={show('code')} />
      <Select need label="One more proof" value={proof} onChange={setProof} options={[{ id: 'pin', label: 'My PIN on this phone' }, { id: 'id', label: 'Photo of my ID and face' }, { id: 'rec', label: 'Recovery code' }]} />
      <Field need label="New password" value={f.word} onChange={up('word')} secret hint="At least 8 characters" error={show('word')} />
      <Field need label="Repeat new password" value={f.again} onChange={up('again')} secret error={show('again')} />
      <Buttons><Button label="Set new password" onPress={() => { setTried(true); if (Object.values(e).every((x) => !x)) go.start('Login'); }} /><Button kind="plain" label="Back to sign in" onPress={go.back} /></Buttons>
      <P>Your PIN stays the same.</P><TextLink onPress={() => go.to('PinForgot')}>Forgot your PIN too? Set a new one</TextLink>
    </Screen>
  );
}

export function NewPhone() {
  const go = useGo();
  const [ok, setOk] = useState(true);
  return (
    <Screen title="This phone is new" onBack={go.back}>
      <P>For your safety, we check that it is you.</P>
      <Group><Row icon="smartphone" title="Phone model and system" sub="To know your phone again" /><Row icon="fingerprint" title="Device ID from Binas Core" sub="A number for this phone" /><Row icon="rotate-ccw-clock" title="First and last use" sub="To find unusual use" /></Group>
      <Note>We do not read your contacts, photos, messages or other apps.</Note>
      <Card pad={8} style={{ paddingHorizontal: 18 }}><Check label="I understand and agree" value={ok} onChange={setOk} /></Card>
      <Buttons><Button label="Continue" disabled={!ok} onPress={() => go.to('Otp', { next: 'NewPin' })} /><Button kind="plain" label="Cancel" onPress={go.back} /></Buttons>
    </Screen>
  );
}
export function NewProof() {
  const go = useGo();
  const [step, setStep] = useState(0);
  const [tab, setTab] = useState<'old' | 'id' | 'branch'>('old');
  const [ready, setReady] = useState(false);
  return (
    <Screen title="One more proof" onBack={step ? () => setStep(0) : go.back}>
      <P>A code and a PIN can be stolen. So we ask for one more proof.</P>
      <StepPills names={['Prove it is you', 'Ready']} at={step} />
      {step === 0 ? (
        <Panel id={tab}>
          <Tabs value={tab} onChange={setTab} items={[['old', 'Old phone'], ['id', 'ID and face'], ['branch', 'Branch']]} />
          {tab === 'old' ? <Card style={{ gap: 6 }}><P>Open Binas Core on your old phone and tap <Txt w="bold" size={14.5}>Yes, it is me</Txt>. Check that both phones show this number.</P><Big value="47"><Txt size={14} c={color.sub}>ends in 4 minutes</Txt></Big></Card> : null}
          {tab === 'id' ? <IdProof onReady={setReady} /> : null}
          {tab === 'branch' ? <Card style={{ gap: 14 }}><P>Bring your ID to any branch. Staff can open this phone for you.</P><Button kind="plain" icon="map-pin" label="Find a branch" onPress={() => go.to('Branches')} /></Card> : null}
          {tab === 'branch' ? null : <Button label="Next: Ready" disabled={tab === 'id' && !ready} onPress={() => setStep(1)} />}
        </Panel>
      ) : (
        <Panel id="ready"><Card><View style={{ alignItems: 'center' }}><Seal /></View><Big value={money(500000)}><Txt size={14.5} c={color.sub} center>most you can send in a day, until 26 Dec</Txt></Big><P center>This lower limit protects you after a change of phone. Your old phone is signed out now.</P></Card><Buttons><Button label="Start" onPress={() => { set({ signedUp: true }); go.main(); }} /><Button kind="plain" label="Cancel" onPress={() => go.start('Login')} /></Buttons></Panel>
      )}
    </Screen>
  );
}
export function NoApp() {
  const go = useGo();
  const [tab, setTab] = useState<'joint' | 'company'>('joint');
  const joint = tab === 'joint';
  return (
    <Screen title="This account is not in the app" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['joint', 'Joint account'], ['company', 'Company account']]} />
      <Panel id={tab}>
        <Card style={{ gap: 6 }}><Big value={joint ? 'Joint account' : 'Company account'}><Txt size={14.5} c={color.sub}>{joint ? 'more than one owner' : 'for business use'}</Txt></Big><P center>{joint ? 'A joint account cannot be used in the app. Each owner can use it at a branch, and gets SMS messages about it.' : 'A company account cannot be used in the app. Please use the corporate portal on a computer.'}</P>{joint ? <P center>Do you also have your own account? Register with that number.</P> : null}</Card>
        <Buttons><Button label="Use my own account" onPress={() => go.to('Register')} />{joint ? <Button kind="plain" icon="map-pin" label="Find a branch" onPress={() => go.to('Branches')} /> : null}<Button kind="plain" icon="phone" label="Call us" onPress={() => go.to('Help')} /></Buttons>
      </Panel>
    </Screen>
  );
}
