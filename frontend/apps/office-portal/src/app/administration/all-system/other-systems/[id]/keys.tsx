'use client';

import { useRef, useState } from 'react';
import { Button, Card, Chip, Confirm, Fields, Note, Table, TextField, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../../core';
import { useSaving } from '../../../../../shared/data';
import { Can, useRights } from '../../../../../shared/me';
import { Form, fullDay, fullTime, Went } from '../../../../../shared/parts';
import { makeKey, type MadeKey } from '../../../../../shared/system-key';

type System = Schemas['OtherSystemFull'];
type Key = Schemas['SystemKey'];
const states: Record<Key['state'], [string, Tone]> = { works: ['Works', 'good'], stopped: ['Stopped', 'bad'], over: ['Over', 'off'] };

const inDays = (n: number) => { const at = new Date(); at.setDate(at.getDate() + n); return [at.getFullYear(), at.getMonth() + 1, at.getDate()].map((x) => String(x).padStart(2, '0')).join('-'); };

export function Keys({ system: s, again }: { system: System; again: () => void }) {
  const { makes } = useRights();
  const saving = useSaving();
  const [stop, setStop] = useState<Key>();
  return (
    <>
      <Can make="access.system.add_key"><NewKey system={s} again={again} /></Can>
      <Went saving={saving} />
      {saving.saved && <Note tone="good">The key is stopped. A second person looks at it afterwards.</Note>}
      <Table label="Keys" rows={s.keys} rowKey={(k) => k.id} empty="No key yet." columns={[
        { name: 'Fingerprint', cell: (k) => <span className="num">{k.fingerprint}</span> },
        { name: 'Made', cell: (k) => `${fullTime(k.made_at)}, ${k.made_by.name}` },
        { name: 'Works until', cell: (k) => fullDay(k.ends_on) },
        { name: 'Last used', cell: (k) => (k.last_at ? fullTime(k.last_at) : 'Never') },
        { name: 'State', cell: (k) => <><Chip tone={states[k.state][1]}>{states[k.state][0]}</Chip>{k.stopped_at && <> {fullTime(k.stopped_at)}, {k.stopped_by}</>}</> },
        { name: '', cell: (k) => k.state === 'works' && makes('access.system.stop_key') && <button type="button" className="text-button" aria-label={`Stop the key ${k.fingerprint}`} onClick={() => setStop(k)}>Stop</button> },
      ]} />
      <Confirm open={stop !== undefined} title="Stop this key?" action="Yes, stop it" busy={saving.busy} onClose={() => setStop(undefined)} onConfirm={() => {
        const key = stop!.id;
        saving.begin('access.system.stop_key');
        void saving.save({ stop: key }, (header) => core.POST('/systems/{id}/keys/{key}/stop', { params: { path: { id: s.id, key }, header } })).then((ok) => { setStop(undefined); if (ok) again(); });
      }}>
        <p>{s.name}, key {stop?.fingerprint}. It stops at once and never works again. What the system asked and what still waits can then not be approved either, unless another key works.</p>
      </Confirm>
    </>
  );
}

function NewKey({ system: s, again }: { system: System; again: () => void }) {
  const [until, setUntil] = useState(() => inDays(365));
  const [shown, setShown] = useState<MadeKey>();
  // A second try after a lost answer sends the same key.
  const made = useRef<MadeKey>(undefined);
  const saving = useSaving();
  const [copied, setCopied] = useState(false);
  const [cannot, setCannot] = useState(false);
  if (shown) {
    return (
      <Card title="The new key">
        <Note tone="wait">Copy it now and give it to {s.name} in a safe way, not by email. It is never shown again, and nobody can read it here. It works once a second person has approved it.</Note>
        <Fields><TextField label="Key" readOnly spellCheck={false} value={shown.key} onFocus={(e) => e.target.select()} /></Fields>
        <div className="row">
          <Button look="main" onClick={() => void navigator.clipboard.writeText(shown.key).then(() => setCopied(true), () => setCopied(false))}>{copied ? 'Copied' : 'Copy the key'}</Button>
          <Button onClick={() => { made.current = undefined; setShown(undefined); saving.back(); again(); }}>I have it</Button>
        </div>
        <Went saving={saving} />
      </Card>
    );
  }
  return (
    <Form right="access.system.add_key" title="New key" action="Make a key" saving={saving} fields={['ends_on']} onSave={async () => {
      try { made.current ??= await makeKey(); } catch { setCannot(true); return; }
      const key = made.current;
      let took = false;
      await saving.save({ key: key.id, until }, async (header) => {
        const got = await core.PUT('/systems/{id}/keys/{key}', { params: { path: { id: s.id, key: key.id }, header }, body: { fingerprint: key.fingerprint, ends_on: until } });
        took = got.error === undefined;
        return got;
      });
      if (took) setShown(key);
    }}>
      <p>To change a key without a stop, make the new one first and stop the old one when the system uses the new one. Two keys can work at the same time.</p>
      {cannot && <Note tone="bad">This browser cannot make a key. Open the portal with its https address.</Note>}
      <Fields><TextField label="Works until" type="date" required value={until} onChange={(e) => setUntil(e.target.value)} problem={saving.at('ends_on')} hint="At most 400 days. You hear 14 days before that it ends." /></Fields>
    </Form>
  );
}
