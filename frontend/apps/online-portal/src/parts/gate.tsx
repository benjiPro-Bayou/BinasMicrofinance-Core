'use client';

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { momentText, type Input, type Me, type ProofKind, type Try } from '@binas/client-parts';
import { LANGUAGES, t, type LanguageId } from '@binas/languages';
import { Button, Note, SelectField, Tabs, TextField } from '@binas/ui-web';
import { codeFrom, CodeField, Failed, Form, Go, Send, TestCode, useWork } from '../shared/kit';
import { ask, enters, speaks, useBank } from '../shared/state';

/** A way in that is not finished. The branch can need a day for it, so this tab remembers it. */
type Way = Try & { token: string };
const KEY = 'binas-online-way';
const remembered = (): Way | undefined => { try { return JSON.parse(sessionStorage.getItem(KEY) ?? '') as Way; } catch { return undefined; } };

export const Language = ({ plain }: { plain?: boolean }) => {
  const { start, language } = useBank();
  const offered = LANGUAGES.filter((l) => l.id === 'en' || start?.languages.some((x) => x.code === l.id));
  return <div className="language"><SelectField label={t('Language')} hideLabel={plain} value={language} options={offered.map((l) => ({ value: l.id, name: l.own }))} onChange={(e) => void speaks(e.target.value as LanguageId).catch(() => {})} /></div>;
};

/** What somebody sees who is not signed in. */
export function Gate() {
  const { start, left } = useBank();
  const [way, setWay] = useState(remembered);
  const [view, setView] = useState<'in' | 'join' | 'forgot'>('in');
  const [done, setDone] = useState<Try['kind']>();
  useEffect(() => { document.title = start ? `${t('Online banking')}, ${start.name}` : t('Online banking'); }, [start]);
  const goes = (next?: Try) => {
    const now = next && { ...next, token: next.token ?? way?.token ?? '' };
    if (now?.step === 'done') { setDone(now.kind); setView('in'); }
    const on = now && now.step !== 'done' ? now : undefined;
    if (on) sessionStorage.setItem(KEY, JSON.stringify({ ...on, test_code: undefined })); else sessionStorage.removeItem(KEY);
    setWay(on);
  };
  return (
    <div className="gate">
      <header>
        <div className="gate-brand">{start?.logo && <img src={start.logo} alt="" width={34} height={34} />}<strong>{start?.name}</strong></div>
        <div><p className="gate-line">{t('Your savings and loans, on any computer.')}</p><p>{t('The same username and password as in the app.')}</p></div>
        <Language plain />
      </header>
      <main>
        <div className="gate-form stack">
          {start?.test && <Note tone="wait">{t('This is a test copy. Nothing here is real money.')}</Note>}
          {way ? <Step way={way} goes={goes} /> : view === 'join' ? <Join goes={goes} back={() => setView('in')} /> : view === 'forgot' ? <Forgot goes={goes} back={() => setView('in')} join={() => setView('join')} /> : (
            <>
              {done && <Note tone="good">{done === 'password' ? t('Your new password works now. Sign in with it.') : t('Online banking is open. Sign in now.')}</Note>}
              {left === 'idle' && <Note>{t('You were signed out because nothing happened for some minutes.')}</Note>}
              {left === 'over' && <Note>{t('You were signed out. Sign in again.')}</Note>}
              {left === 'out' && <Note tone="good">{t('You are signed out. Close this window on a computer that others use too.')}</Note>}
              <SignIn goes={(x) => { setDone(undefined); goes(x); }} join={() => setView('join')} forgot={() => setView('forgot')} />
            </>
          )}
        </div>
      </main>
    </div>
  );
}

function SignIn({ goes, join, forgot }: { goes: (t: Try) => void; join: () => void; forgot: () => void }) {
  const { language } = useBank();
  const [f, setF] = useState({ name: '', word: '' });
  const [tried, setTried] = useState(false);
  const w = useWork();
  return (
    <Form label={t('Sign in')} onSend={() => { setTried(true); if (f.name.trim() && f.word) void w.run(async () => goes(await ask<Try>('POST', '/web/sign-in', { username: f.name.trim().toLowerCase(), password: f.word, language } satisfies Input['webSignIn']))); }}>
      <h1>{t('Sign in')}</h1>
      <TextField label={t('Username')} required autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={40} value={f.name} problem={tried && !f.name.trim() ? t('Write your username.') : undefined} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <TextField label={t('Password')} required type="password" autoComplete="current-password" maxLength={200} value={f.word} problem={tried && !f.word ? t('Write your password.') : undefined} onChange={(e) => setF({ ...f, word: e.target.value })} />
      <Failed text={w.error} />
      <Send label={t('Sign in')} busy={w.busy} />
      <Button onClick={join}>{t('Create an access')}</Button>
      <button type="button" className="text-button" onClick={forgot}>{t('Forgot password?')}</button>
      <p className="soft">{t('We never ask for your PIN, your password or a code. Not by phone, not by SMS and not in the app.')}</p>
    </Form>
  );
}

const digits = (text: string) => text.replace(/\D/g, '').length;
function Join({ goes, back }: { goes: (t: Try) => void; back: () => void }) {
  const { language } = useBank();
  const [f, setF] = useState({ account: '', first: '', last: '', mobile: '', email: '', user: '', word: '', again: '' });
  const [tried, setTried] = useState(false);
  const w = useWork();
  const user = f.user.trim().toLowerCase();
  const no: Partial<Record<keyof typeof f, string>> = {
    account: digits(f.account) < 6 ? t('Write the account number, as it stands in your passbook.') : '', first: f.first.trim() ? '' : t('Write your first name.'), last: f.last.trim() ? '' : t('Write your last name.'),
    mobile: digits(f.mobile) < 9 ? t('Write your full phone number.') : '', user: /^[a-z0-9][a-z0-9._-]{3,39}$/.test(user) ? '' : t('A username has 4 to 40 small letters, digits, points or lines.'),
    word: f.word.length < 8 ? t('The password needs at least 8 characters.') : '', again: f.again !== f.word ? t('The two passwords are not the same.') : '',
  };
  const field = (key: keyof typeof f, label: string, more: Omit<Parameters<typeof TextField>[0], 'label'> = {}) => <TextField label={label} required value={f[key]} maxLength={100} problem={(tried && no[key]) || undefined} onChange={(e) => setF({ ...f, [key]: e.target.value })} {...more} />;
  return (
    <Form label={t('Create your access')} onSend={() => { setTried(true); if (!Object.values(no).some(Boolean)) void w.run(async () => goes(await ask<Try>('POST', '/web/join', { account: f.account.replace(/\s/g, ''), first_name: f.first.trim(), last_name: f.last.trim(), mobile: f.mobile.trim(), email: f.email.trim() || undefined, username: user, password: f.word, language } satisfies Input['webJoin']))); }}>
      <h1>{t('Create your access')}</h1>
      <p>{t('You need the account number from your passbook. Do you use the app already? Then sign in with the same username and password.')}</p>
      {field('account', t('Account number'), { inputMode: 'numeric', maxLength: 40 })}
      {field('first', t('First name'), { autoComplete: 'given-name' })}
      {field('last', t('Last name'), { autoComplete: 'family-name' })}
      {field('mobile', t('Mobile number'), { type: 'tel', autoComplete: 'tel', maxLength: 30, hint: t('The one that your branch knows') })}
      {field('email', t('Email'), { type: 'email', autoComplete: 'email', maxLength: 200, required: false })}
      {field('user', t('Username'), { autoComplete: 'username', autoCapitalize: 'none', spellCheck: false, maxLength: 40 })}
      {field('word', t('Password'), { type: 'password', autoComplete: 'new-password', maxLength: 200, hint: t('At least 8 characters') })}
      {field('again', t('Repeat password'), { type: 'password', autoComplete: 'new-password', maxLength: 200 })}
      <Note>{t('An account with more than one owner, or of a company or group, cannot be used here. You can use it at every branch.')}</Note>
      <Failed text={w.error} />
      <Send label={t('Continue')} busy={w.busy} />
      <Button onClick={back}>{t('I have an access')}</Button>
    </Form>
  );
}

/** Two proofs are needed: a code of the authenticator app or a recovery code, and then one by SMS. */
function Forgot({ goes, back, join }: { goes: (t: Try) => void; back: () => void; join: () => void }) {
  const { language } = useBank();
  const [f, setF] = useState({ name: '', code: '' });
  const w = useWork();
  return (
    <Form label={t('Forgot password?')} onSend={() => { if (f.name.trim() && f.code.trim()) void w.run(async () => goes(await ask<Try>('POST', '/web/forgot', { username: f.name.trim().toLowerCase(), code: f.code.trim(), language }))); }}>
      <h1>{t('Forgot password?')}</h1>
      <p>{t('You choose a new one after two proofs: a code from your authenticator app or one of your recovery codes, and a code by SMS.')}</p>
      <TextField label={t('Username')} required autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={40} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <TextField label={t('Code from the app, or a recovery code')} required autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} maxLength={20} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value })} />
      <Failed text={w.error} />
      <Send label={t('Continue')} busy={w.busy} off={!f.name.trim() || !f.code.trim()} />
      <Button onClick={back}>{t('Back')}</Button>
      <Note>{t('You have neither? In the app, your PIN gives you a new password: Settings, Change my password. Without the app, create a new access with your ID.')}</Note>
      <button type="button" className="text-button" onClick={join}>{t('Create an access')}</button>
    </Form>
  );
}

function Step({ way, goes }: { way: Way; goes: (t?: Try) => void }) {
  const step = (path: string, body?: object) => ask<Try>(path ? 'POST' : 'GET', `/try${path}`, body, way.token);
  const stop = () => goes();
  if (way.step === 'code') return <Code way={way} goes={goes} stop={stop} />;
  if (way.step === 'password') return <NewPassword give={async (password) => goes(await step('/password', { password }))} stop={stop} />;
  if (way.step === 'proof') return <Proof way={way} give={async (proof, papers) => goes(await step('/proof', { proof, papers }))} stop={stop} />;
  return <Waiting way={way} look={async () => goes(await step(''))} again={() => goes({ ...way, step: 'proof' })} stop={stop} />;
}

const AGAIN = 45;
function Code({ way, goes, stop }: { way: Way; goes: (t?: Try) => void; stop: () => void }) {
  const signs = way.kind === 'web_in';
  const [code, setCode] = useState('');
  const [lost, setLost] = useState(false);
  const [left, setLeft] = useState(AGAIN);
  const w = useWork();
  useEffect(() => { const clock = setInterval(() => setLeft((x) => Math.max(0, x - 1)), 1000); return () => clearInterval(clock); }, []);
  const full = lost ? code.replace(/[^a-z0-9]/gi, '').length === 10 : code.length === 6;
  const give = () => w.run(async () => {
    try {
      if (!signs) { goes(await ask<Try>('POST', '/try/code', { code }, way.token)); return; }
      const me = await ask<Me>('POST', '/web/code', { code: code.trim() }, way.token);
      goes();
      enters(me);
    } catch (e) { setCode(''); throw e; }
  });
  return (
    <Form label={t('Enter the code')} onSend={() => { if (full) void give(); }}>
      <h1>{lost ? t('Use a recovery code') : t('Enter the code')}</h1>
      <p>{lost ? t('You wrote ten of them down when you set up the authenticator app. Each works once.') : codeFrom(way)}</p>
      <CodeField key={String(lost)} label={lost ? t('Recovery code') : t('Code')} long={lost} value={code} onChange={(x) => { setCode(x); w.setError(''); }} />
      {way.test_code && !lost && <TestCode code={way.test_code} />}
      <Failed text={w.error} />
      <Send label={signs ? t('Sign in') : t('Continue')} busy={w.busy} off={!full} />
      {way.by !== 'app' && !lost && <Button disabled={left > 0 || w.busy} onClick={() => w.run(async () => { goes({ ...await ask<Try>('POST', '/try/code-again', undefined, way.token) }); setLeft(AGAIN); setCode(''); })}>{left ? t('Send again in {seconds} seconds', { seconds: left }) : t('Send again')}</Button>}
      {signs && way.by === 'app' && <Button onClick={() => { setLost(!lost); setCode(''); w.setError(''); }}>{lost ? t('I have my phone') : t('I do not have my phone')}</Button>}
      <Button onClick={stop}>{t('Back')}</Button>
      <p className="soft">{t('Never give this code to anybody, also not to our staff.')}</p>
    </Form>
  );
}

function NewPassword({ give, stop }: { give: (word: string) => Promise<void>; stop: () => void }) {
  const [f, setF] = useState({ word: '', again: '' });
  const w = useWork();
  const differ = !!f.again && f.again !== f.word;
  return (
    <Form label={t('Choose a new password')} onSend={() => { if (f.word.length >= 8 && f.word === f.again) void w.run(() => give(f.word)); }}>
      <h1>{t('Choose a new password')}</h1>
      <TextField label={t('New password')} required type="password" autoComplete="new-password" maxLength={200} hint={t('At least 8 characters')} value={f.word} onChange={(e) => setF({ ...f, word: e.target.value })} />
      <TextField label={t('Repeat new password')} required type="password" autoComplete="new-password" maxLength={200} problem={differ ? t('The two passwords are not the same.') : undefined} value={f.again} onChange={(e) => setF({ ...f, again: e.target.value })} />
      <Failed text={w.error} />
      <Send label={t('Set new password')} busy={w.busy} off={f.word.length < 8 || f.word !== f.again} />
      <Button onClick={stop}>{t('Stop')}</Button>
    </Form>
  );
}

const MOST = 4_000_000; // letters in base64, as the agreement allows
/** A picture of at most 2,000 points, as JPEG. Nothing of it stays in the browser. */
async function picture(name: string, file: File): Promise<{ name: string; content: string } | undefined> {
  const all = await createImageBitmap(file).catch(() => undefined);
  if (!all) return undefined;
  const by = Math.min(1, 2000 / Math.max(all.width, all.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(all.width * by);
  canvas.height = Math.round(all.height * by);
  canvas.getContext('2d')!.drawImage(all, 0, 0, canvas.width, canvas.height);
  const content = canvas.toDataURL('image/jpeg', 0.85).split(',')[1] ?? '';
  return content && content.length <= MOST ? { name, content } : undefined;
}
const proofs: Record<ProofKind, () => string> = { old_phone: () => t('My phone'), papers: () => t('ID and face'), branch: () => t('Branch') };
function Proof({ way, give, stop }: { way: Way; give: (kind: ProofKind, papers?: { name: string; content: string }[]) => Promise<void>; stop: () => void }) {
  const kinds = way.proofs ?? ['branch'];
  const [papers, setPapers] = useState<Record<string, { name: string; content: string } | undefined>>({});
  const w = useWork();
  const wanted = [['front', t('Front of your ID')], ['back', t('Back of your ID')], ['face', t('Your face')]] as const;
  const all = wanted.every(([name]) => papers[name]);
  const body: Record<ProofKind, ReactNode> = {
    old_phone: <><p>{t('Open the app on your phone. It asks you there. Both show the same number.')}</p><Go label={t('Ask my phone')} busy={w.busy} onClick={() => w.run(() => give('old_phone'))} /></>,
    papers: (
      <>
        {wanted.map(([name, label]) => <TextField key={name} label={label} required type="file" accept="image/*" hint={papers[name] ? t('This picture is ready.') : undefined} onChange={(e) => { const file = e.target.files?.[0]; void w.run(async () => { const got = file && await picture(name, file); setPapers((x) => ({ ...x, [name]: got })); if (file && !got) w.setError(t('This picture cannot be read. Choose another one.')); }); }} />)}
        <p className="soft">{t('The pictures go straight to us. They do not stay on this computer.')}</p>
        <Go label={t('Send')} busy={w.busy} off={!all} onClick={() => w.run(() => give('papers', wanted.map(([name]) => papers[name]!)))} />
      </>
    ),
    branch: <><p>{t('Bring your ID to any branch. Staff can open online banking for you.')}</p><Go label={t('I go to a branch')} busy={w.busy} onClick={() => w.run(() => give('branch'))} /></>,
  };
  return (
    <div className="stack">
      <h1>{way.kind === 'web_join' ? t('Confirm who you are') : t('One more proof')}</h1>
      <p>{way.kind === 'web_join' ? t('We compare the pictures with what your branch has.') : t('A password and a code can be stolen. So we ask for one more proof, only this first time.')}</p>
      <Tabs label={t('Proof')} items={kinds.map((k) => ({ name: proofs[k](), content: body[k] }))} />
      <Failed text={w.error} />
      <Button onClick={stop}>{t('Stop')}</Button>
    </div>
  );
}

function Waiting({ way, look, again, stop }: { way: Way; look: () => Promise<void>; again: () => void; stop: () => void }) {
  const w = useWork();
  const latest = useRef(look);
  useEffect(() => { latest.current = look; });
  const refused = way.step === 'refused';
  useEffect(() => {
    if (refused) return;
    const clock = setInterval(() => void w.run(() => latest.current()), 5000);
    return () => clearInterval(clock);
  }, [refused]); // eslint-disable-line react-hooks/exhaustive-deps
  if (refused) return <div className="stack"><h1>{t('Online banking was not opened')}</h1><Note tone="wait">{t('We could not see that it is you. Please go to a branch with your ID. Staff look at it together with you.')}</Note><Button look="main" onClick={stop}>{t('Start again')}</Button></div>;
  const late = !!way.until && new Date(way.until).getTime() < Date.now();
  return (
    <div className="stack">
      <h1>{way.proof === 'old_phone' ? t('Look at your phone') : t('Thank you')}</h1>
      {way.proof === 'old_phone' && way.shown ? <><p>{t('Say yes there when it shows this number:')}</p><p className="figure">{way.shown}</p>{way.until && <p className={late ? 'field-problem' : 'soft'}>{late ? t('The time is over. Ask again or choose another proof.') : t('until {when}', { when: momentText(way.until) })}</p>}</>
        : <p>{way.visit ? t('We wait for you at a branch. Bring your ID.') : t('We check your pictures now, most often within one working day. You get an SMS when online banking is open. You can close this window.')}</p>}
      <Failed text={w.error} />
      {(late || (way.proofs?.length ?? 0) > 1) && <Button look={late ? 'main' : 'plain'} onClick={again}>{t('Choose another proof')}</Button>}
      <Button onClick={stop}>{t('Stop')}</Button>
    </div>
  );
}
