'use client';

import Link from 'next/link';
import { useRef, useState } from 'react';
import { Button, Card, Chip, Confirm, Details, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, fullTime, Loaded, Went } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { home, states, usedBy } from '../secrets-vault';

type Secret = Schemas['Secret'];
type Reason = Schemas['SecretReason'];
const right = 'secrets.secret.save';
const fields: Record<string, string> = { key: 'New value', username: 'User name', password: 'New password', access_key: 'Access key', secret_key: 'Secret key',
  user: 'User name', client_id: 'Client ID', client_secret: 'Client secret', certificate: 'Certificate', certificate_key: 'Key of the certificate', sign_key: 'Key for signing', authority: 'Certificate of their authority' };
/** These can be read by everybody around, the others show dots. */
const plain = ['username', 'access_key'];
const reasons: Record<Reason, string> = { planned: 'Planned change', known: 'It may be known to others', asked: 'The provider asked' };

export function ChangeSecret({ name }: { name: string }) {
  const list = useLoad('secrets', (signal) => core.GET('/secrets', { signal }));
  return (
    <Loaded from={list}>
      {({ items }) => {
        const s = items.find((one) => one.name === name);
        return s ? <Known key={s.version} secret={s} again={list.again} /> : <><PageHead title="Secret not found" crumb={<Link href={home}>Secrets vault</Link>} /><Note tone="bad">This secret does not exist.</Note></>;
      }}
    </Loaded>
  );
}

function Known({ secret: s, again }: { secret: Secret; again: () => void }) {
  return (
    <>
      <PageHead title={s.text} crumb={<Link href={home}>Secrets vault</Link>}><Chip tone={states[s.state][1]}>{states[s.state][0]}</Chip></PageHead>
      <Card title="This secret">
        <Details items={[
          ['Used by', usedBy(s.used_by)], ['Last changed', s.changed_at ? fullTime(s.changed_at) : 'Never'],
          ['Changed by', s.changed_by ?? (s.changed_at ? s.version ? 'The system' : 'Put there on the server' : 'Nobody yet')],
          ['Next change', s.next_at ? fullDay(s.next_at.slice(0, 10)) : 'After the first one'], ['Reason of the last change', s.reason ? reasons[s.reason] : 'Not known'],
        ]} />
        <KeptOne secret={s} again={again} />
      </Card>
      <NewValue secret={s} again={again} />
    </>
  );
}

/** The value before, as long as the vault keeps it. */
function KeptOne({ secret: s, again }: { secret: Secret; again: () => void }) {
  const { makes } = useRights();
  const saving = useSaving();
  const [ask, setAsk] = useState(false);
  if (!s.kept_until) return null;
  if (s.fields.length === 0) return <Note>The key before still works until {fullTime(s.kept_until)}, so that nothing stops.</Note>;
  return (
    <>
      <Note>The one before is kept until {fullTime(s.kept_until)}. If the new one does not work, you can use it again.</Note>
      <Went saving={saving} />
      {makes(right) && !saving.sent && <div className="row"><Button onClick={() => setAsk(true)}>Use the one before again</Button></div>}
      <Confirm open={ask} title="Use the one before again?" action="Send for approval" busy={saving.busy} onClose={() => setAsk(false)} onConfirm={() => {
        saving.begin(right);
        void saving.save({ back: s.name, version: s.version }, (header) => core.POST('/secrets/{secret}/back', { params: { path: { secret: s.name }, header }, body: { version: s.version } })).then((ok) => { setAsk(false); if (ok) again(); });
      }}>
        <p>{s.text}. The value of today is then taken out of the vault.</p>
      </Confirm>
    </>
  );
}

function NewValue({ secret: s, again }: { secret: Secret; again: () => void }) {
  const [values, setValues] = useState<Record<string, string>>({});
  const [repeated, setRepeated] = useState<Record<string, string>>({});
  const [differ, setDiffer] = useState('');
  const { f, set } = useForm({ keep_hours: 24, every_days: s.every_days, reason: 'planned' as Reason });
  const saving = useSaving();
  // What was typed goes into the vault once, also when the second step is tried again.
  const put = useRef<{ typed: string; id: string }>(undefined);
  const made = s.fields.length === 0;
  const send = async () => {
    const wrong = s.fields.find((name) => !plain.includes(name) && values[name] !== repeated[name]);
    setDiffer(wrong ?? '');
    if (wrong) return;
    const ok = await saving.save({ secret: s.name, ...f, typed: made ? '' : values }, async (header) => {
      const typed = JSON.stringify(values);
      if (!made && put.current?.typed !== typed) {
        const id = newId();
        const got = await core.POST('/secrets/{secret}/values/{value}', { params: { path: { secret: s.name, value: id } }, body: { values } });
        if (got.error !== undefined) return got;
        put.current = { typed, id };
      }
      return core.PUT('/secrets/{secret}', { params: { path: { secret: s.name }, header }, body: { ...f, version: s.version, value: put.current?.id } });
    });
    if (ok) again();
  };
  return (
    <Form right={right} title={made ? 'New key' : s.changed_at ? 'New value' : 'First value'} saving={saving} fields={s.fields} onSave={() => void send()}>
      {made && <p>The system makes this key itself and changes it every {some(s.every_days, 'day')}. Change it now if somebody may know it. Nothing stops.</p>}
      <Fields>
        {s.fields.map((name) => plain.includes(name)
          ? <TextField key={name} label={fields[name] ?? name} required autoComplete="off" spellCheck={false} maxLength={8000} value={values[name] ?? ''} onChange={(e) => setValues({ ...values, [name]: e.target.value })} problem={saving.at(name)} />
          : [
              <TextField key={name} label={fields[name] ?? name} type="password" required autoComplete="new-password" maxLength={8000} value={values[name] ?? ''} onChange={(e) => setValues({ ...values, [name]: e.target.value })} problem={saving.at(name)} hint={s.name.startsWith('hook-') ? 'At least 16 signs. The receiver checks the signature with the same key' : undefined} />,
              <TextField key={`${name} again`} label={`Repeat: ${(fields[name] ?? name).toLowerCase()}`} type="password" required autoComplete="new-password" maxLength={8000} value={repeated[name] ?? ''} onChange={(e) => setRepeated({ ...repeated, [name]: e.target.value })} problem={differ === name ? 'These two are not the same.' : undefined} />,
            ])}
        {!made && s.changed_at && <SelectField label="Keep the one before for" value={String(f.keep_hours)} onChange={(e) => set('keep_hours', Number(e.target.value))} options={[{ value: '24', name: '24 hours' }, { value: '1', name: '1 hour' }, { value: '0', name: 'Take it out at once' }]} />}
        <SelectField label="Reason" required value={f.reason} onChange={(e) => set('reason', e.target.value as Reason)} options={Object.entries(reasons).map(([value, name]) => ({ value, name }))} />
        <SelectField label="Next change" value={String(f.every_days)} onChange={(e) => set('every_days', Number(e.target.value))} options={[...new Set([30, 90, 180, 365, s.every_days])].sort((a, b) => a - b).map((n) => ({ value: String(n), name: `After ${n} days` }))} />
      </Fields>
      {!made && <Note>It goes straight into the vault. After that nobody can read it on a screen again, also not the second person.</Note>}
    </Form>
  );
}
