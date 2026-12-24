'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { Button, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../core';
import { CodeField, LinkApp, NewPassword, passwordHint, RecoveryCodes, WhereIsTheCode } from '../../shared/codes';
import { useForm, useSaving } from '../../shared/data';
import { Gate } from './gate';

type Me = Schemas['Me'];
type Step = { at: 'password' } | { at: 'code'; sent: Schemas['SignInStep'] } | { at: 'setup'; me: Me };

export function SignIn({ to }: { to: string }) {
  const [step, setStep] = useState<Step>({ at: 'password' });
  const [name, setName] = useState('');
  const router = useRouter();
  /** What is next: something of the own account, or the portal. */
  const go = useCallback(async () => {
    const { data } = await core.GET('/me').catch(() => ({ data: undefined }));
    if (data?.step === 'open') router.replace(to);
    else if (data) setStep({ at: 'setup', me: data });
  }, [router, to]);
  useEffect(() => { void go(); }, [go]); // perhaps signed in already
  switch (step.at) {
    case 'password': return <Password name={name} setName={setName} next={(sent) => setStep({ at: 'code', sent })} />;
    case 'code': return <Code sent={step.sent} setSent={(sent) => setStep({ at: 'code', sent })} back={() => setStep({ at: 'password' })} next={() => void go()} />;
    case 'setup': return <Setup key={step.me.needs[0]} me={step.me} next={() => void go()} />;
  }
}

function Password({ name, setName, next }: { name: string; setName: (name: string) => void; next: (sent: Schemas['SignInStep']) => void }) {
  const [password, setPassword] = useState('');
  const saving = useSaving();
  return (
    <Gate title="Sign in" text="Use your staff account.">
      <form className="stack" noValidate onSubmit={(e) => {
        e.preventDefault();
        if (saving.busy) return;
        void saving.save({ name, password }, async () => {
          const got = await core.POST('/sign-in', { body: { username: name, password } });
          if (got.data) next(got.data);
          return got;
        });
      }}>
        <TextField label="Username" required autoFocus autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={60} value={name} onChange={(e) => setName(e.target.value)} problem={saving.at('username')} />
        <TextField label="Password" type="password" required autoComplete="current-password" maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} problem={saving.at('password')} />
        {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
        <Button look="main" type="submit" disabled={saving.busy}>{saving.busy ? 'One moment' : 'Sign in'}</Button>
      </form>
      <Link href="/sign-in/forgot">Forgot password or first sign in?</Link>
    </Gate>
  );
}

function Code({ sent, setSent, back, next }: { sent: Schemas['SignInStep']; setSent: (sent: Schemas['SignInStep']) => void; back: () => void; next: () => void }) {
  const [code, setCode] = useState('');
  const saving = useSaving();
  const again = useSaving();
  const over = saving.problem?.code === 'not_signed_in' || again.problem?.code === 'not_signed_in';
  return (
    <Gate title={sent.by === 'app' ? 'Code from your app' : 'Code from the SMS'}>
      <WhereIsTheCode sent={sent} />
      <form className="stack" noValidate onSubmit={(e) => {
        e.preventDefault();
        if (saving.busy) return;
        void saving.save({ code }, () => core.POST('/sign-in/code', { body: { code } })).then((ok) => { if (ok) next(); });
      }}>
        <CodeField value={code} onChange={setCode} problem={saving.at('code')} hint="No code? One of your recovery codes works here too." />
        {over ? <Note tone="wait">This took too long. Start again with your password.</Note>
          : (saving.problem && saving.problem.field !== 'code' ? saving.problem : again.problem) && <Note tone="bad">{(saving.problem ?? again.problem)?.text}</Note>}
        <Button look="main" type="submit" disabled={saving.busy || over}>Go on</Button>
      </form>
      <div className="row">
        <Button onClick={back}>Back</Button>
        {sent.by === 'sms' && <Button disabled={again.busy || over} onClick={() => void again.save({}, async () => {
          const got = await core.POST('/sign-in/again');
          if (got.data) setSent(got.data);
          return got;
        })}>Send the SMS again</Button>}
      </div>
      <p className="soft">Lost phone, new number or no code left? Your administrator checks who you are and helps.</p>
    </Gate>
  );
}

function Setup({ me, next }: { me: Me; next: () => void }) {
  switch (me.needs[0]) {
    case 'password': return <Gate title="Choose a new password" text="Your password is too old."><EndedPassword me={me} next={next} /></Gate>;
    case 'app': return <Gate title="Link an authenticator app" text="Your institution asks for it. From now on the code comes from the app and not by SMS."><LinkApp prove={false} done={next} /></Gate>;
    default: return <Gate title="Your recovery codes"><RecoveryCodes prove={false} done={next} /></Gate>;
  }
}

function EndedPassword({ me, next }: { me: Me; next: () => void }) {
  const { f, set } = useForm({ old: '', password: '', again: '' });
  const saving = useSaving();
  return (
    <form className="stack" noValidate onSubmit={(e) => {
      e.preventDefault();
      if (saving.busy || f.password !== f.again) return;
      void saving.save(f, () => core.PUT('/me/password', { body: { old: f.old, password: f.password } })).then((ok) => { if (ok) next(); });
    }}>
      <TextField label="Password until now" type="password" required autoComplete="current-password" maxLength={128} value={f.old} onChange={(e) => set('old', e.target.value)} problem={saving.at('old')} />
      <NewPassword value={f.password} again={f.again} onValue={(x) => set('password', x)} onAgain={(x) => set('again', x)} saving={saving} hint={passwordHint(me.password_rules)} />
      {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
      <Button look="main" type="submit" disabled={saving.busy || !f.password || f.password !== f.again}>Save</Button>
    </form>
  );
}
