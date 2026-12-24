'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Note, Tabs, TextField } from '@binas/ui-web';
import { core } from '../../../core';
import { CodeField, NewPassword, TestCode } from '../../../shared/codes';
import { useForm, useSaving } from '../../../shared/data';
import { Gate } from '../gate';

export function Forgot() {
  const [open, setOpen] = useState(0);
  const [name, setName] = useState('');
  const [asked, setAsked] = useState<{ test_code?: string }>();
  const [chosen, setChosen] = useState(false);
  if (chosen) {
    return (
      <Gate title="Your password is saved" text="Now sign in with it. A 6 digit code follows, as always.">
        <Note tone="good">All your open sessions ended.</Note>
        <ButtonLink look="main" href="/sign-in">Sign in</ButtonLink>
      </Gate>
    );
  }
  return (
    <Gate title="Choose a password" text="When you forgot it, or for your first sign in.">
      <Tabs label="Ways to a new password" open={open} onOpen={setOpen} items={[
        { name: 'Code to my phone', content: <Ask name={name} setName={setName} done={(a) => { setAsked(a); setOpen(1); }} /> },
        { name: 'I have a code', content: <Choose name={name} setName={setName} asked={asked} done={() => setChosen(true)} /> },
        { name: 'Ask an administrator', content: (
          <div className="stack">
            <p>Call your administrator or go there. The administrator checks who you are and sends a code with 8 digits to your registered phone. It works for a day. Then open &quot;I have a code&quot;.</p>
            <p>Administrators always need another administrator for this, and so does everybody whose phone number changed today.</p>
          </div>
        ) },
      ]} />
      <Link href="/sign-in">Back to sign in</Link>
    </Gate>
  );
}

const Name = ({ name, setName, problem }: { name: string; setName: (name: string) => void; problem?: string }) => (
  <TextField label="Username" required autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={60} value={name} onChange={(e) => setName(e.target.value)} problem={problem} />
);

function Ask({ name, setName, done }: { name: string; setName: (name: string) => void; done: (asked: { test_code?: string }) => void }) {
  const saving = useSaving();
  return (
    <form className="stack" noValidate onSubmit={(e) => {
      e.preventDefault();
      if (saving.busy) return;
      void saving.save({ name }, async () => {
        const got = await core.POST('/password/forgotten', { body: { username: name } });
        if (got.data) done(got.data);
        return got;
      });
    }}>
      <Name name={name} setName={setName} problem={saving.at('username')} />
      <p className="soft">We send a code to the phone number registered for this user.</p>
      {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
      <Button look="main" type="submit" disabled={saving.busy}>Send the code</Button>
    </form>
  );
}

function Choose({ name, setName, asked, done }: { name: string; setName: (name: string) => void; asked?: { test_code?: string }; done: () => void }) {
  const { f, set } = useForm({ code: '', password: '', again: '' });
  const saving = useSaving();
  return (
    <form className="stack" noValidate onSubmit={(e) => {
      e.preventDefault();
      if (saving.busy || f.password !== f.again) return;
      void saving.save({ name, ...f }, () => core.POST('/password/new', { body: { username: name, code: f.code, password: f.password } })).then((ok) => { if (ok) done(); });
    }}>
      {asked && <Note>If this user exists and may do this, a code with 8 digits is on the way to the registered phone.</Note>}
      <TestCode code={asked?.test_code} />
      <Name name={name} setName={setName} problem={saving.at('username')} />
      <CodeField label="Code from the SMS" hint="8 digits. We never ask you for it." value={f.code} onChange={(x) => set('code', x)} problem={saving.at('code')} />
      <NewPassword value={f.password} again={f.again} onValue={(x) => set('password', x)} onAgain={(x) => set('again', x)} saving={saving} hint="Long is better than complicated, for example four words, a number and a symbol" />
      {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
      <Button look="main" type="submit" disabled={saving.busy || !f.password || f.password !== f.again}>Save the password</Button>
    </form>
  );
}
