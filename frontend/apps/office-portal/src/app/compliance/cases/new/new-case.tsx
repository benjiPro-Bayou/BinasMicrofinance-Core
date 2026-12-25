'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { Fields, FindField, PageHead, TextArea, type Choice } from '@binas/ui-web';
import { clientsOf, findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { useGo } from '@binas/staff-web/portal';
import { home } from '../words';

const right = 'monitoring.case.open';

export function NewCase() {
  const asked = (corrected(right)?.content.client_id as string | undefined) ?? useSearchParams().get('client');
  const first = useLoad<Choice[]>(`client ${asked}`, async () => ({ data: asked ? await clientsOf([asked]) : [] }));
  return (
    <>
      <PageHead title="New case" crumb={<><Link href={home}>Cases</Link> / New</>} />
      <Loaded from={first}>{([client]) => <Open first={client} />}</Loaded>
    </>
  );
}

function Open({ first }: { first?: Choice }) {
  const [id] = useState(newId);
  const go = useGo();
  const [client, setClient] = useState(first);
  const { f, set } = useForm({ reason: '' }, right);
  const saving = useSaving(right);
  return (
    <Form right={right} saving={saving} fields={['client_id', 'reason']} onSave={async () => {
      if (!client) return saving.miss('client_id');
      const body = { client_id: client.id, reason: f.reason.trim() };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/monitoring/cases/{id}', { params: { path: { id }, header }, body }))) go(`${home}/${id}`);
    }}>
      <Fields><FindField label="Client" required value={client} onChange={setClient} find={findClients()} problem={saving.at('client_id')} /></Fields>
      <TextArea label="Why" required maxLength={500} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="What somebody saw or heard. Cases from alerts begin at the alert" />
    </Form>
  );
}
