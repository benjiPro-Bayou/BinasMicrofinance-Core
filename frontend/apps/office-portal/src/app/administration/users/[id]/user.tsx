'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { Button, Card, Confirm, Details, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { doneNow, useLoad, useSaving } from '../../../../shared/data';
import { Can, useMe, useRights } from '../../../../shared/me';
import { fullDay, fullTime, Loaded, Went } from '../../../../shared/parts';
import { Warnings } from '../../../../shared/rights';
import { home as systems } from '../../all-system/other-systems/other-systems';
import { CodeWent } from '../code-went';
import { UserForm } from '../user-form';
import { StateChip } from '../users';
import { UserRoles } from './user-roles';

type UserFull = Schemas['UserFull'];
type Reset = Schemas['UserReset']['checked'];
type Lost = Schemas['UserUnlink']['reason'];

const results: Record<Schemas['SignInTry']['result'], string> = {
  signed_in: 'Signed in', wrong_password: 'Wrong password', wrong_code: 'Wrong code', locked: 'Refused, locked', refused: 'Refused', asked_code: 'Asked for a new password',
};

export function User({ id }: { id: string }) {
  const user = useLoad(id, (signal) => core.GET('/users/{id}', { params: { path: { id } }, signal }));
  const router = useRouter();
  const system = user.problem?.code === 'another_system';
  useEffect(() => { if (system) router.replace(`${systems}/${id}`); }, [system, id, router]);
  if (system) return <Loaded from={{}}>{() => null}</Loaded>;
  return <Loaded from={user}>{(u) => <Known key={u.id} user={u} again={user.again} />}</Loaded>;
}

function Known({ user: u, again }: { user: UserFull; again: () => void }) {
  const { me } = useMe();
  const [open, setOpen] = useState(0);
  const [sent, setSent] = useState<Schemas['CodeSent']>();
  const [done, setDone] = useState('');
  const [warnings, setWarnings] = useState<Schemas['Together'][]>();
  const { makes } = useRights();
  const own = me?.id === u.id;
  const finish = (text: string, answer?: Schemas['CodeSent']) => { setDone(text); setSent(answer); setWarnings(undefined); again(); };
  return (
    <>
      <PageHead title={`${u.first_name} ${u.last_name}`} crumb={<Link href="/administration/users">Users</Link>}><StateChip state={u.state} /></PageHead>
      {done && <Note tone="good">{done}</Note>}
      <Warnings of={warnings} />
      {sent && <CodeWent sent={sent} />}
      <Tabs label="User" open={open} onOpen={setOpen} items={[
        { name: 'User', content: (
          <Card>
            <Details items={[
              ['Username', u.username], ['Email', u.email || 'None'], ['Office', u.office.name], ['Employee', u.employee?.name ?? 'None'],
              ['Roles', u.roles.map((r) => `${r.role.name}${r.office ? `, ${r.office.name}` : ''}`).join('; ') || 'None yet'], ['Registered phone', u.phone],
              ['Code at sign in', u.app_linked_at ? `Authenticator app, linked ${fullTime(u.app_linked_at)}` : u.needs_app ? 'SMS, must link an app' : 'SMS'],
              ['Recovery codes', `${u.recovery_left} of 10 left`],
              ['Access', `${fullDay(u.starts_on)} to ${u.ends_on ? fullDay(u.ends_on) : 'no end'}`],
              ...(u.locked_until ? [['Locked until', fullTime(u.locked_until)] as [string, string]] : []),
            ]} />
          </Card>
        ) },
        ...(own ? [] : [
          { name: 'Roles', content: <UserRoles key={u.version} user={u} done={(answer) => { finish('Saved.'); setWarnings(answer.warnings); setOpen(0); }} /> },
          { name: 'Edit', content: <UserForm key={u.version} id={u.id} user={u} done={() => { finish('Saved.'); setOpen(0); }} /> },
          ...(makes('access.user.reset_password') || makes('access.user.change_phone') || makes('access.user.unlock') || makes('access.user.unlink_app') || makes('access.user.sign_out')
            ? [{ name: 'Help with the sign in', content: <Help user={u} finish={finish} /> }] : []),
        ]),
        { name: 'Signed in', content: (
          <Table label="Sign in tries" rows={u.tries} rowKey={(t) => t.at} empty="No try yet." columns={[
            { name: 'When', cell: (t) => fullTime(t.at) }, { name: 'Result', cell: (t) => results[t.result] },
            { name: 'Device', cell: (t) => t.device }, { name: 'Network address', cell: (t) => <span className="num">{t.origin}</span> },
          ]} />
        ) },
      ]} />
      {own && <Note>This is you. Another administrator changes your access. Your password and codes are in <Link href="/administration/profile">your profile</Link>.</Note>}
    </>
  );
}

function Help({ user: u, finish }: { user: UserFull; finish: (text: string, sent?: Schemas['CodeSent']) => void }) {
  const path = { id: u.id };
  const saving = useSaving();
  const [checked, setChecked] = useState<Reset | ''>('');
  const [reason, setReason] = useState<Lost>('lost_phone');
  const [phone, setPhone] = useState('');
  const [ask, setAsk] = useState<'reset' | 'unlink' | 'phone' | 'out'>();
  const { save } = saving;
  const run = async () => {
    const what = ask;
    saving.begin({ reset: 'access.user.reset_password', unlink: 'access.user.unlink_app', phone: 'access.user.change_phone', out: 'access.user.sign_out' }[what ?? 'out']);
    let sent: Schemas['CodeSent'] | undefined;
    const ok = await save({ what, checked, reason, phone, version: u.version }, async (header) => {
      switch (what) {
        case 'reset': {
          const got = await core.POST('/users/{id}/reset', { params: { path, header }, body: { checked: checked || 'call' } });
          sent = doneNow(got);
          return got;
        }
        case 'unlink': return core.POST('/users/{id}/unlink-app', { params: { path, header }, body: { reason } });
        case 'phone': return core.PUT('/users/{id}/phone', { params: { path, header }, body: { version: u.version, phone } });
        default: return core.POST('/users/{id}/sign-out', { params: { path, header } });
      }
    });
    setAsk(undefined);
    if (!ok) return;
    setPhone('');
    setChecked('');
    finish({ reset: 'The old password stopped, and all sessions ended.', unlink: 'The app is unlinked. Codes come by SMS again.', phone: 'The phone number is changed.', out: 'All sessions of this user ended.' }[what ?? 'out'], sent);
  };
  const first = u.state === 'new';
  return (
    <>
      {saving.problem?.field !== 'phone' && <Went saving={saving} />}
      {u.state === 'locked' && (
        <Can make="access.user.unlock"><Card title="Unlock">
          <p>Too many wrong tries. It opens by itself at {u.locked_until && fullTime(u.locked_until)}. Unlock it earlier only after you talked with this person.</p>
          <div className="row"><Button disabled={saving.busy} onClick={() => { saving.begin('access.user.unlock'); void save({ unlock: u.id }, (header) => core.POST('/users/{id}/unlock', { params: { path, header } })).then((ok) => { if (ok) finish('Unlocked.'); }); }}>Unlock</Button></div>
        </Card></Can>
      )}
      <Can make="access.user.reset_password"><Card title={first ? 'Send a code again' : 'Reset the password'}>
        <p>{first ? 'This user has not chosen a password yet. A new code ends the one before.' : 'For a user who forgot it. A code with 8 digits goes to the registered phone, and the user chooses the new password. You never see it. The old password stops when a second person approves.'}</p>
        <Fields>
          <SelectField label="How you checked the person" required value={checked} onChange={(e) => setChecked(e.target.value as Reset)}
            options={[{ value: '', name: 'Choose' }, { value: 'face_to_face', name: 'Face to face' }, { value: 'call', name: 'Call to the registered phone' }]} />
        </Fields>
        <div className="row"><Button disabled={!checked || saving.busy} onClick={() => setAsk('reset')}>{first ? 'Send a code again' : 'Reset the password'}</Button></div>
      </Card></Can>
      {u.app_linked_at && (
        <Can make="access.user.unlink_app"><Card title="Unlink the authenticator app">
          <Fields>
            <SelectField label="Reason" value={reason} onChange={(e) => setReason(e.target.value as Lost)}
              options={[{ value: 'lost_phone', name: 'Lost phone' }, { value: 'app_deleted', name: 'App deleted' }, { value: 'codes_seen', name: 'Recovery codes seen by others' }]} />
          </Fields>
          <div className="row"><Button disabled={saving.busy} onClick={() => setAsk('unlink')}>Unlink the app</Button></div>
        </Card></Can>
      )}
      <Can make="access.user.change_phone"><Card title="Change the registered phone">
        <p>The old number gets a message. For 24 hours the new number cannot be used to choose a forgotten password.</p>
        <Fields><TextField label="New phone number" type="tel" autoComplete="off" maxLength={30} value={phone} onChange={(e) => setPhone(e.target.value)} problem={saving.at('phone')} /></Fields>
        <div className="row"><Button disabled={!phone.trim() || saving.busy} onClick={() => setAsk('phone')}>Change the phone</Button></div>
      </Card></Can>
      <Can make="access.user.sign_out"><Card title="Sign out everywhere">
        <p>Ends every open session of this user at once.</p>
        <div className="row"><Button look="danger" disabled={saving.busy} onClick={() => setAsk('out')}>Sign out everywhere</Button></div>
      </Card></Can>
      <Confirm open={ask !== undefined} title={{ reset: 'Send a code?', unlink: 'Unlink the app?', phone: 'Change the phone?', out: 'Sign out everywhere?' }[ask ?? 'out']} action="Yes, do it" busy={saving.busy} onConfirm={() => void run()} onClose={() => setAsk(undefined)}>
        <p>{u.first_name} {u.last_name}, {u.username}. {ask === 'out' ? 'It happens at once, and a second person checks it afterwards.' : 'It happens when a second person approves.'}</p>
      </Confirm>
    </>
  );
}
