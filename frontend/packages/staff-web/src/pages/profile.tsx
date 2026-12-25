'use client';

import { useState } from 'react';
import { Button, Card, Details, Fields, Note, PageHead, Pills, TextField } from '@binas/ui-web';
import { core, signedOut } from '../core';
import { LinkApp, NewPassword, OwnCode, passwordHint, RecoveryCodes } from '../codes';
import { useForm, useSaving } from '../data';
import { useMe, type Me } from '../me';
import { fullDay, fullTime } from '../parts';
import { setTextSize, textSizes, useTextSize, type TextSize } from '../text-size';

const results = { signed_in: 'signed in', wrong_password: 'wrong password', wrong_code: 'wrong code', locked: 'locked', refused: 'refused', asked_code: 'new password asked' };

export function Profile() {
  const { me, again } = useMe();
  const size = useTextSize();
  const [open, setOpen] = useState<'app' | 'unlink' | 'codes'>();
  const [done, setDone] = useState('');
  if (!me) return null;
  const finish = (text: string) => { setOpen(undefined); setDone(text); again(); };
  return (
    <>
      <PageHead title="My profile and password">
        <Button onClick={() => void core.POST('/me/sign-out').finally(() => dispatchEvent(new Event(signedOut)))}>Sign out</Button>
      </PageHead>
      {done && <Note tone="good">{done}</Note>}
      <Card title="Profile">
        <Details items={[
          ['Name', me.name], ['Username', me.username], ['Office', me.office.name], ['Role', me.roles.join(', ') || (me.administrator ? 'Administrator' : 'No rights yet')],
          ['Email', me.email || 'None'], ['Registered phone', me.phone],
          ['Before this', me.before ? `${fullTime(me.before.at)}, ${results[me.before.result]}, ${me.before.device}` : 'First sign in'],
        ]} />
        <p className="soft">Something wrong, or a sign in that was not yours? Tell your administrator.</p>
      </Card>
      <Card title="Size of the letters">
        <Pills label="Size of the letters" value={String(size)} onChange={(v) => setTextSize(Number(v) as TextSize)} options={Object.entries(textSizes).map(([value, name]) => ({ value, name }))} />
        <p className="soft">It counts in this browser, for all pages. The letters also follow the setting of the browser.</p>
      </Card>
      <ChangePassword me={me} done={() => finish('Your password is changed. Your other sessions ended.')} />
      <Card title="Code at sign in">
        <Details items={[
          ['The code comes', me.app_linked_at ? `From an authenticator app, linked ${fullTime(me.app_linked_at)}` : `By SMS to ${me.phone}`],
          ['Recovery codes', `${me.recovery_left} of 10 left`],
        ]} />
        {open === 'app' && <LinkApp prove done={() => finish('From now on the code comes from your app.')} onCancel={() => setOpen(undefined)} />}
        {open === 'unlink' && <Unlink done={() => finish('From now on the code comes by SMS.')} onCancel={() => setOpen(undefined)} />}
        {open === 'codes' && <RecoveryCodes prove done={() => finish('Your new recovery codes work. The old ones do not.')} onCancel={() => setOpen(undefined)} />}
        {!open && (
          <div className="row">
            {me.app_linked_at ? !me.app_needed && <Button onClick={() => setOpen('unlink')}>Go back to SMS</Button> : <Button onClick={() => setOpen('app')}>Link an authenticator app</Button>}
            <Button onClick={() => setOpen('codes')}>Make new recovery codes</Button>
          </div>
        )}
        <p className="soft">{me.app_needed ? 'Your institution asks for the app.' : 'The app is your choice. It also works when SMS is late.'} A new phone number needs an administrator.</p>
      </Card>
    </>
  );
}

function ChangePassword({ me, done }: { me: Me; done: () => void }) {
  const empty = { old: '', password: '', again: '', code: '' };
  const { f, set, setForm } = useForm(empty);
  const saving = useSaving();
  return (
    <Card title="Change password">
      <form className="stack" noValidate onSubmit={(e) => {
        e.preventDefault();
        if (saving.busy || f.password !== f.again) return;
        void saving.save(f, () => core.PUT('/me/password', { body: { old: f.old, password: f.password, code: f.code } })).then((ok) => { if (ok) { setForm(empty); done(); } });
      }}>
        <Fields>
          <TextField label="Current password" type="password" required autoComplete="current-password" maxLength={128} value={f.old} onChange={(e) => set('old', e.target.value)} problem={saving.at('old')} />
          <NewPassword value={f.password} again={f.again} onValue={(x) => set('password', x)} onAgain={(x) => set('again', x)} saving={saving} hint={passwordHint(me.password_rules)} />
        </Fields>
        <OwnCode code={f.code} onCode={(x) => set('code', x)} saving={saving} />
        {saving.problem && !saving.problem.field && <Note tone="bad">{saving.problem.text}</Note>}
        <div className="row"><Button look="main" type="submit" disabled={saving.busy || !f.password || f.password !== f.again}>Change password</Button></div>
        <p className="soft">Last changed on {fullTime(me.password_set_at)}{me.password_ends_on && `. It ends on ${fullDay(me.password_ends_on)}`}. Your other sessions end, and you get a message.</p>
      </form>
    </Card>
  );
}

function Unlink({ done, onCancel }: { done: () => void; onCancel: () => void }) {
  const [code, setCode] = useState('');
  const saving = useSaving();
  return (
    <form className="stack" noValidate onSubmit={(e) => {
      e.preventDefault();
      void saving.save({ code }, () => core.DELETE('/me/app', { params: { header: { 'Proof-Code': code } } })).then((ok) => { if (ok) done(); });
    }}>
      <OwnCode code={code} onCode={setCode} saving={saving} />
      {saving.problem && saving.problem.field !== 'code' && <Note tone="bad">{saving.problem.text}</Note>}
      <div className="row"><Button look="main" type="submit" disabled={saving.busy || !code}>Unlink the app</Button><Button onClick={onCancel}>Cancel</Button></div>
    </form>
  );
}
