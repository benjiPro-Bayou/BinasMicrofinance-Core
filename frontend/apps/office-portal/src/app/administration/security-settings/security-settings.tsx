'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Details, Fields, Figures, Note, PageHead, SelectField, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { useForm } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { NumberField, useSecurity, type SecurityRules } from '../../../shared/security';

export function SecuritySettings() {
  const security = useSecurity();
  const [open, setOpen] = useState(0);
  return (
    <>
      <PageHead title="Security settings" />
      <Loaded from={security.loaded}>{(s) => <Known key={s.version} settings={s} security={security} open={open} setOpen={setOpen} />}</Loaded>
    </>
  );
}

function Known({ settings: s, security, open, setOpen }: { settings: Schemas['SecuritySettings']; security: ReturnType<typeof useSecurity>; open: number; setOpen: (at: number) => void }) {
  const { f, set } = useForm(s.rules);
  const network = (i: number, change: Partial<Schemas['Network']>) => set('networks', f.networks.map((n, at) => at === i ? { ...n, ...change } : n));
  // One form for all tabs, so nothing typed on another tab is lost.
  const form = (content: React.ReactNode) => (
    <Form right="access.setting.save" saving={security.saving} fields={[]} onSave={() => void security.save(s.version, f)}>{content}</Form>
  );
  return (
    <>
      <Figures items={[
        { name: 'Use an authenticator app', value: `${s.numbers.with_app} of ${s.numbers.users}`, note: 'The others get an SMS' },
        { name: 'Locked users', value: String(s.numbers.locked), href: '/administration/users' },
        { name: 'Signed in now', value: String(s.numbers.signed_in), href: '/administration/staff-sessions' },
      ]} />
      <Tabs label="Security settings" open={open} onOpen={setOpen} items={[
        { name: 'Sign in', content: form(
          <>
            <Details items={[['First proof', 'Password'], ['Second proof', 'Code by SMS or authenticator app'], ['The code changes every', '30 seconds in the app'], ['Recovery codes', '10 for each user']]} />
            <Note>The code cannot be switched off. A stolen SIM card can get SMS codes, so we suggest the app for administrators and for people who approve.</Note>
            <Fields>
              <SelectField label="Authenticator app is needed for" value={f.app_needed_for} onChange={(e) => set('app_needed_for', e.target.value as SecurityRules['app_needed_for'])}
                options={[{ value: 'nobody', name: 'Nobody, the user chooses' }, { value: 'administrators', name: 'Administrators' }, { value: 'everybody', name: 'Everybody' }]} />
              <NumberField label="Lock after wrong tries" least={3} most={10} value={f.tries} onChange={(n) => set('tries', n)} />
              <NumberField label="Unlock after" unit="minutes" least={5} most={1440} value={f.locked_minutes} onChange={(n) => set('locked_minutes', n)} />
            </Fields>
            <p><Link href="/administration/all-organization/password-rules">Password rules</Link></p>
          </>,
        ) },
        { name: 'Sessions', content: form(
          <Fields>
            <NumberField label="Sign out when idle" unit="minutes" least={5} most={240} value={f.idle_minutes} onChange={(n) => set('idle_minutes', n)} />
            <NumberField label="Longest session" unit="hours" least={1} most={24} value={f.longest_hours} onChange={(n) => set('longest_hours', n)} />
            <NumberField label="Sessions for each user" least={1} most={10} value={f.sessions} onChange={(n) => set('sessions', n)} hint="One more sign in ends the oldest" />
          </Fields>,
        ) },
        { name: 'Network', content: form(
          <>
            <p>{f.networks.length === 0 ? 'The portal opens from every network. Add the networks of the institution to limit it.' : f.networks_for === 'everybody' ? 'Only these networks may use the portal.' : 'The portal opens from every network. Roles that are set so count only in these.'} You come from <strong className="num">{s.your_address}</strong>.</p>
            {f.networks.map((n, i) => (
              <Fields key={i}>
                <TextField label={`Name of network ${i + 1}`} required maxLength={60} value={n.name} onChange={(e) => network(i, { name: e.target.value })} />
                <TextField label={`Address range ${i + 1}`} required maxLength={60} placeholder="10.1.0.0/16" value={n.range} onChange={(e) => network(i, { range: e.target.value })} />
                <div className="row"><Button aria-label={`Remove network ${i + 1}`} onClick={() => set('networks', f.networks.filter((_, at) => at !== i))}>Remove</Button></div>
              </Fields>
            ))}
            <div className="row"><Button onClick={() => set('networks', [...f.networks, { name: '', range: '' }])}>Add a network</Button></div>
            <Fields>
              <SelectField label="Only from these networks" value={f.networks_for} onChange={(e) => set('networks_for', e.target.value as SecurityRules['networks_for'])}
                options={[{ value: 'everybody', name: 'Everybody' }, { value: 'roles', name: 'Only roles that are set so' }]} />
              <NumberField label="Requests a minute for each user" least={60} most={6000} value={f.requests_a_minute} onChange={(n) => set('requests_a_minute', n)} />
              <NumberField label="Wrong tries a minute from one address" least={3} most={1000} value={f.wrong_a_minute} onChange={(n) => set('wrong_a_minute', n)} hint="A whole branch may share one address" />
              <NumberField label="Rows in a file that compliance is told about" least={10} most={20000} value={f.export_told_rows} onChange={(n) => set('export_told_rows', n)} hint="Everybody who may see who exported reports gets a notice" />
            </Fields>
          </>,
        ) },
        { name: 'Roles and access', content: form(
          <>
            <Fields>
              <TextField label="Working hours from" type="time" required value={f.work_from} onChange={(e) => set('work_from', e.target.value)} hint="For roles that count only in working hours" />
              <TextField label="Working hours until" type="time" required value={f.work_until} onChange={(e) => set('work_until', e.target.value)} />
              <NumberField label="Review the access every, months" least={1} most={12} value={f.review_months} onChange={(n) => set('review_months', n)} />
              <NumberField label="Time to answer, days" least={7} most={60} value={f.review_days} onChange={(n) => set('review_days', n)} hint="Then roles without an answer end" />
            </Fields>
            <p><Link href="/administration/roles">Roles and role matrix</Link></p>
          </>,
        ) },
      ]} />
    </>
  );
}
