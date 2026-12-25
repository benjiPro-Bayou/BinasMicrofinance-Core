'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Card, Fields, PageHead, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { OfficeLimitForm } from '@binas/staff-web/limits/forms';
import { LimitDetails, StateChip, StoppedPayments } from '@binas/staff-web/limits/lists';
import { placesOf, type Limit } from '@binas/staff-web/limits/words';
import { Can } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';

const home = '/administration/office-limits';
const right = 'limits.limit.save';

export function OneLimit({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/office-limits/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={one}>{(l) => <Known key={l.version} l={l} again={one.again} />}</Loaded>;
}

function Known({ l, again }: { l: Limit; again: () => void }) {
  const router = useRouter();
  const [work, setWork] = useState<'change' | 'end' | undefined>(() => (corrected(right, '/end') ? 'end' : undefined));
  const close = () => setWork(undefined);
  return (
    <>
      <PageHead title={placesOf(l.offices)} crumb={<Link href={home}>Office limits</Link>}><StateChip of={l.state} /></PageHead>
      {work === 'change' ? <OfficeLimitForm instead={l} close={close} done={() => router.push(home)} /> : (
        <>
          {work === 'end' && <End l={l} close={close} done={() => { close(); again(); }} />}
          <Card title="Limit">
            <LimitDetails of={l} />
            {l.state !== 'ended' && !work && <Can make={right}><div className="row"><Button onClick={() => setWork('change')}>Change it</Button><Button look="danger" onClick={() => setWork('end')}>End it now</Button></div></Can>}
          </Card>
          <h2>What it stopped</h2>
          <StoppedPayments by={l.id} />
        </>
      )}
    </>
  );
}

function End({ l, close, done }: { l: Limit; close: () => void; done: () => void }) {
  const { f, set } = useForm({ reason: '' }, right, '/end');
  const saving = useSaving(right, '/end');
  return (
    <Form title="End this limit" right={right} saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: l.version, reason: f.reason };
      if (await saving.save({ end: l.id, ...body }, (header) => core.PUT('/office-limits/{id}/end', { params: { path: { id: l.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="After the approval the other limits still count" /></Fields>
    </Form>
  );
}
