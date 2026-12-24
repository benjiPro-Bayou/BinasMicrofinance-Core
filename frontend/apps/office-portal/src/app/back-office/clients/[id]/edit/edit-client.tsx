'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { CheckField, Note, PageHead, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { fromInput, toInput, valueAt, type Entry } from '@binas/staff-web/clients/entry';
import { Addresses, changed, General, People, type Change, type ClientForm } from '@binas/staff-web/clients/form';
import { needed } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';

const right = 'clients.client.save';
type Full = Schemas['ClientFull'];
type Loading = { c: Full; form: ClientForm; employee?: Choice };

export function EditClient({ id }: { id: string }) {
  const all = useLoad<Loading>(id, async (signal) => {
    const { data: c, error } = await core.GET('/clients/{id}', { params: { path: { id } }, signal });
    if (!c) return { error };
    const works = c.details.person?.employee_id;
    const [form, employee] = await Promise.all([
      core.GET('/client-form', { params: { query: { office: c.client.office.id } }, signal }), works ? core.GET('/employees/{id}', { params: { path: { id: works } }, signal }) : undefined,
    ]);
    if (!form.data) return { error: form.error };
    return { data: { c, form: form.data, employee: works ? { id: works, name: employee?.data ? `${employee.data.first_name} ${employee.data.last_name}` : 'Somebody who works here' } : undefined } };
  });
  return <Loaded from={all}>{(l) => <Edit key={l.c.version} {...l} />}</Loaded>;
}

function Edit({ c, form, employee }: Loading) {
  const { id, name, office } = c.client;
  const place = `/back-office/clients/${id}`;
  const router = useRouter();
  const [e, setE] = useState<Entry>(() => {
    const sent = corrected(right)?.content as Schemas['ClientInput'] | undefined;
    return { ...fromInput(sent ?? c.details, { office, employee }), office };
  });
  /** Phone and email are only shown in part, so an empty field cannot mean that they go away. */
  const [gone, setGone] = useState<('mobile' | 'email')[]>([]);
  const [sent, setSent] = useState<unknown>();
  const saving = useSaving();
  const body = useMemo(() => {
    const { staff_id: _, ...input } = toInput(e, form.country, c.version);
    return { ...input, ...Object.fromEntries(gone.map((what) => [what, ''])) };
  }, [e, gone, form, c.version]);
  // A text stays at its field until somebody changes the field.
  const at = (field: string) => (saving.at(field) && JSON.stringify(valueAt(sent, field)) === JSON.stringify(valueAt(body, field)) ? saving.at(field) : undefined);
  const shared = { e, change: ((next) => setE((now) => changed(now, next))) as Change, form, needs: needed(form.rules, e.kind), at };
  const saved = { mobile: c.client.mobile, email: c.email };
  const field = saving.problem?.field;
  return (
    <>
      <PageHead title={`Change ${name}`} crumb={<><Link href="/back-office/clients">Clients</Link> / <Link href={place}>{name}</Link></>} />
      <Form right={right} saving={saving} fields={field && at(field) ? [field] : []} onCancel={() => router.push(place)} onSave={async () => {
        setSent(body);
        if (await saving.save({ id, ...body }, (header) => core.PUT('/clients/{id}', { params: { path: { id }, header }, body }))) router.push(place);
      }}>
        <Note>Papers, photo and signature are changed on the page of the client. Another office or somebody else who looks after the client is an action there.</Note>
        <h3>General</h3>
        <General {...shared} saved={saved} />
        {(['mobile', 'email'] as const).filter((what) => saved[what]).map((what) => (
          <CheckField key={what} label={what === 'mobile' ? 'The client has no mobile number any more' : 'The client has no email address any more'} checked={gone.includes(what)}
            onChange={(x) => setGone(x.target.checked ? [...gone, what] : gone.filter((o) => o !== what))} />
        ))}
        <Addresses {...shared} />
        <People {...shared} />
      </Form>
    </>
  );
}
