'use client';

import { useEffect, useState } from 'react';
import { encode } from 'uqr';
import { Button, CheckField, Fields, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../core';
import { useSaving, type Saving } from './data';

type Sent = { by?: 'sms' | 'app'; phone?: string; ends_at?: string; test_code?: string };

/** Where the code comes from. Only the core of a test copy ever gives the code itself. */
export function WhereIsTheCode({ sent }: { sent: Sent }) {
  return (
    <>
      <p className="soft">
        {sent.by === 'app' ? 'Your authenticator app shows a new code every 30 seconds.'
          : sent.ends_at ? `We sent it to ${sent.phone}. It works for ${minutesUntil(sent.ends_at)}.` : null}
      </p>
      {sent.by === 'sms' && !sent.ends_at && <Note tone="wait">No SMS went out just now. Send it again, or use one of your recovery codes.</Note>}
      <TestCode code={sent.test_code} />
    </>
  );
}

export const TestCode = ({ code }: { code?: string }) => code ? <Note tone="wait">Test copy: no SMS was sent. The code is <strong className="num">{code}</strong></Note> : null;

function minutesUntil(moment: string) {
  const minutes = Math.max(1, Math.round((new Date(moment).getTime() - Date.now()) / 60_000));
  return minutes >= 120 ? `${Math.round(minutes / 60)} hours` : minutes === 1 ? '1 minute' : `${minutes} minutes`;
}

export function CodeField({ value, onChange, problem, label = 'Code', hint = 'From SMS or your app, or one of your recovery codes' }: {
  value: string; onChange: (text: string) => void; problem?: string; label?: string; hint?: string;
}) {
  return <TextField label={label} required autoComplete="one-time-code" maxLength={20} value={value} onChange={(e) => onChange(e.target.value)} problem={problem} hint={hint} />;
}

/** Asks for a code to prove a change of the own account. */
export function OwnCode({ code, onCode, saving }: { code: string; onCode: (text: string) => void; saving: Saving }) {
  const [sent, setSent] = useState<Schemas['CodeAsked']>();
  const asking = useSaving();
  return (
    <div className="stack">
      <Fields><CodeField value={code} onChange={onCode} problem={saving.at('code')} /></Fields>
      {sent && <WhereIsTheCode sent={sent} />}
      {asking.problem && <Note tone="bad">{asking.problem.text}</Note>}
      <div className="row">
        <Button disabled={asking.busy} onClick={() => void asking.save({}, async () => {
          const got = await core.POST('/me/code');
          setSent(got.data);
          return got;
        })}>{sent ? 'Send it again' : 'Get a code'}</Button>
      </div>
    </div>
  );
}

export const passwordHint = (r: Schemas['PasswordRules']) =>
  `At least ${r.shortest} characters${r.number && r.symbol ? ', with a number and a symbol' : r.number ? ', with a number' : r.symbol ? ', with a symbol' : ''}`;

/** A new password, typed twice. */
export function NewPassword({ value, again, onValue, onAgain, saving, hint }: {
  value: string; again: string; onValue: (text: string) => void; onAgain: (text: string) => void; saving: Saving; hint: string;
}) {
  return (
    <>
      <TextField label="New password" type="password" required autoComplete="new-password" maxLength={128} value={value} onChange={(e) => onValue(e.target.value)} problem={saving.at('password')} hint={hint} />
      <TextField label="Repeat the new password" type="password" required autoComplete="new-password" maxLength={128} value={again} onChange={(e) => onAgain(e.target.value)}
        problem={again && !value.startsWith(again) && again !== value ? 'This is not the same password.' : undefined} />
    </>
  );
}

/** The picture that an authenticator app scans. */
function Picture({ text }: { text: string }) {
  const { data, size } = encode(text, { border: 2 });
  const path = data.flatMap((line, y) => line.map((dark, x) => dark ? `M${x} ${y}h1v1h-1z` : '')).join('');
  return (
    <svg className="qr" viewBox={`0 0 ${size} ${size}`} role="img" aria-label="Picture for your authenticator app" shapeRendering="crispEdges">
      <rect width={size} height={size} fill="#fff" /><path d={path} fill="#000" />
    </svg>
  );
}

/** Links an authenticator app: scan, then prove it with one code. Who is signed in already also proves the way before. */
export function LinkApp({ prove, done, onCancel }: { prove: boolean; done: () => void; onCancel?: () => void }) {
  const [key, setKey] = useState<Schemas['AppKey']>();
  const [appCode, setAppCode] = useState('');
  const [code, setCode] = useState('');
  const starting = useSaving();
  const saving = useSaving();
  const { save } = starting;
  useEffect(() => {
    void save({}, async () => { const got = await core.POST('/me/app'); setKey(got.data); return got; });
    // One key for each time this opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (starting.problem) return <Note tone="bad">{starting.problem.text}</Note>;
  if (!key) return <span className="loading-line" />;
  return (
    <form className="stack" noValidate onSubmit={(e) => {
      e.preventDefault();
      void saving.save({ appCode, code }, () => core.PUT('/me/app', { body: { app_code: appCode.replace(/\s/g, ''), code: prove ? code : undefined } })).then((ok) => { if (ok) done(); });
    }}>
      <p>Open an app such as Google Authenticator or Microsoft Authenticator on your own phone, tap the plus sign and scan this picture.</p>
      <Picture text={key.address} />
      <p>Cannot scan it? Type this key in the app: <strong className="num key">{key.key.replace(/(.{4})/g, '$1 ')}</strong></p>
      <p className="soft">Show this picture and key to nobody. We never ask for them.</p>
      <Fields>
        <TextField label="Code from your authenticator app" required inputMode="numeric" autoComplete="one-time-code" maxLength={7} value={appCode} onChange={(e) => setAppCode(e.target.value)}
          problem={saving.at('app_code')} hint="6 digits. It changes every 30 seconds." />
      </Fields>
      {prove && <OwnCode code={code} onCode={setCode} saving={saving} />}
      {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
      <div className="row">
        <Button look="main" type="submit" disabled={saving.busy}>Turn it on</Button>
        {onCancel && <Button onClick={onCancel}>Cancel</Button>}
      </div>
    </form>
  );
}

/** Makes ten recovery codes and shows them once. */
export function RecoveryCodes({ prove, done, onCancel }: { prove: boolean; done: () => void; onCancel?: () => void }) {
  const [codes, setCodes] = useState<string[]>();
  const [code, setCode] = useState('');
  const [kept, setKept] = useState(false);
  const saving = useSaving();
  const make = () => void saving.save({ code }, async () => {
    const got = await core.POST('/me/recovery-codes', { body: prove ? { code } : {} });
    setCodes(got.data?.codes);
    return got;
  });
  if (!codes) {
    return (
      <form className="stack" noValidate onSubmit={(e) => { e.preventDefault(); if (!saving.busy) make(); }}>
        <p>Ten codes for the day you do not have your phone. Each works once. Codes you made before stop working.</p>
        {prove && <OwnCode code={code} onCode={setCode} saving={saving} />}
        {saving.problem && saving.problem.field !== 'code' && <Note tone="bad">{saving.problem.text}</Note>}
        <div className="row">
          <Button look="main" type="submit" disabled={saving.busy}>Make my recovery codes</Button>
          {onCancel && <Button onClick={onCancel}>Cancel</Button>}
        </div>
      </form>
    );
  }
  const save = () => {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([`Binas Core recovery codes. Each works once.\r\n\r\n${codes.join('\r\n')}\r\n`], { type: 'text/plain' }));
    link.download = 'recovery-codes.txt';
    link.click();
    URL.revokeObjectURL(link.href);
  };
  return (
    <div className="stack">
      <p>We show them only now.</p>
      <ul className="codes num" aria-label="Recovery codes">{codes.map((c) => <li key={c}>{c}</li>)}</ul>
      <div className="row"><Button onClick={save}>Download</Button><Button onClick={() => print()}>Print</Button></div>
      <CheckField label="I keep these codes in a safe place, not on my phone" checked={kept} onChange={(e) => setKept(e.target.checked)} />
      <div className="row"><Button look="main" disabled={!kept} onClick={done}>Finish</Button></div>
    </div>
  );
}
