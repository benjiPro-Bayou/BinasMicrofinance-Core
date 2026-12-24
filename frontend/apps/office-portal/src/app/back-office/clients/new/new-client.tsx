'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { Button, Card, Fields, FindField, Note, PageHead, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { emptyEntry, fromRegistration, nameOf, partOf, tablesFor, toRegistration, valueAt, type Entry, type Part } from '@binas/staff-web/clients/entry';
import { Addresses, ExtraTables, General, Papers, People, useClientForm } from '@binas/staff-web/clients/form';
import { needed } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { correcting, type Correcting } from '@binas/staff-web/correcting';
import { findOffices, useLoad, useSaving } from '@binas/staff-web/data';
import { useMe } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { Review, type Checked } from './review';

const right = 'clients.client.register';
type Registration = Schemas['ClientRegistration'];
/** What the form begins with: nothing, a form that was kept, or a request that was sent back. */
type Start = { e: Entry; id: string; draft: { id: string; version: number } };

async function named(path: '/offices/{id}' | '/employees/{id}', id: string | undefined, signal: AbortSignal): Promise<Choice | undefined> {
  if (!id) return undefined;
  if (path === '/offices/{id}') { const { data } = await core.GET(path, { params: { path: { id } }, signal }); return data && { id, name: data.name }; }
  const { data } = await core.GET(path, { params: { path: { id } }, signal });
  return data && { id, name: `${data.first_name} ${data.last_name}` };
}

async function sentBack({ content, files }: Correcting, signal: AbortSignal) {
  const sent = content as unknown as Registration;
  const [office, staff, employee] = await Promise.all([
    named('/offices/{id}', sent.client.office_id, signal), named('/employees/{id}', sent.client.staff_id, signal), named('/employees/{id}', sent.client.person?.employee_id, signal),
  ]);
  return fromRegistration(sent, { office, staff, employee, files });
}

export function NewClient({ draft }: { draft?: string }) {
  const own = useMe().me?.office;
  const [back] = useState(correcting);
  const start = useLoad<Start>(`start ${draft}`, async (signal) => {
    const fresh = { id: newId(), draft: { id: newId(), version: 0 } };
    if (back?.action === right) return { data: { ...fresh, e: await sentBack(back, signal) } };
    if (draft) {
      const { data, error } = await core.GET('/drafts/{id}', { params: { path: { id: draft } }, signal });
      return data ? { data: { ...(data.content as Pick<Start, 'e' | 'id'>), draft: data.draft } } : { error };
    }
    // Somebody at a branch registers clients of this branch.
    const { data } = own ? await core.GET('/client-form', { params: { query: { office: own.id } }, signal }) : { data: undefined };
    return { data: { ...fresh, e: { ...emptyEntry(), office: data && own } } };
  });
  return (
    <>
      <PageHead title="New client" crumb={<Link href="/back-office/clients">Clients</Link>} />
      <Loaded from={start}>{(s) => <Steps start={s} />}</Loaded>
    </>
  );
}

function Steps({ start }: { start: Start }) {
  const router = useRouter();
  const [e, setE] = useState(start.e);
  const [part, setPart] = useState<Part | 'review'>('general');
  const [checked, setChecked] = useState<{ result: Checked; body: Registration }>();
  const [sent, setSent] = useState<Registration>();
  const [draft, setDraft] = useState(start.draft);
  const [kept, setKept] = useState<Problem | 'busy' | 'yes'>();
  const { data: form, problem } = useClientForm(e.office?.id);
  const saving = useSaving();
  const { id } = start;
  const body = useMemo(() => toRegistration(e, id, form?.country ?? '', form ? tablesFor(form, e.kind) : []), [e, id, form]);
  const change = (next: Partial<Entry>) => { setKept(undefined); setE((now) => ({ ...now, ...next })); };

  if (!form) {
    return (
      <Card title="Office">
        <Fields><FindField label="Office of the client" required value={e.office} onChange={(office) => change({ office })} find={findOffices} problem={problem?.text} hint="A branch, not a district" /></Fields>
        {e.office && !problem && <span className="loading-line" />}
      </Card>
    );
  }

  /** A text stays at its field until somebody changes the field. */
  const at = (field: string) => {
    const still = (then: unknown) => JSON.stringify(valueAt(then, field)) === JSON.stringify(valueAt(body, field));
    if (field === 'client.office_id' && problem) return problem.text;
    if (saving.problem?.field === field && still(sent)) return saving.problem.text;
    const wrong = checked?.result.wrong.find((w) => w.field === field);
    return wrong && still(checked?.body) ? problemOf({ ...wrong, message: wrong.text }).text : undefined;
  };
  const inClient = (field: string) => at(`client.${field}`);
  const shared = { e, change, form, needs: needed(form.rules, e.kind) };
  const parts: [Part | 'review', string, React.ReactNode][] = [
    ['general', 'General', <General key="general" {...shared} at={inClient} fresh />],
    ['people', e.kind === 'person' ? 'Family' : 'Owners', <People key="people" {...shared} at={inClient} />],
    ['address', 'Address', <Addresses key="address" {...shared} at={inClient} />],
    ['papers', 'Identity and documents', <Papers key="papers" {...shared} at={at} />],
    ...(tablesFor(form, e.kind).length ? [['extra', 'Extra information', <ExtraTables key="extra" {...shared} at={at} sent={body.extra ?? []} />] as [Part, string, React.ReactNode]] : []),
    ['review', 'Review', <Review key="review" e={e} change={change} form={form} body={body} onChecked={(result) => setChecked({ result, body })} open={(p) => setPart(p)} nameOfPart={(p) => parts.find(([x]) => x === p)?.[1] ?? 'General'} />],
  ];
  const step = Math.max(0, parts.findIndex(([p]) => p === part));
  const last = step === parts.length - 1;
  const { missing, wrong, alike } = checked?.result ?? { missing: [], wrong: [], alike: [] };
  const ready = checked !== undefined && JSON.stringify({ ...checked.body, seen: [] }) === JSON.stringify({ ...body, seen: [] })
    && !missing.length && !wrong.length && alike.every((a) => e.seen.includes(a.id) && !a.same.includes('paper'));

  const keep = async () => {
    setKept('busy');
    try {
      const { data, error } = await core.PUT('/drafts/{id}', { params: { path: { id: draft.id } }, body: { version: draft.version, kind: 'client', title: (nameOf(e) || 'Without a name').slice(0, 120), content: { e, id } } });
      if (data) setDraft((now) => ({ ...now, version: data.version }));
      setKept(data ? 'yes' : problemOf(error));
    } catch { setKept(problemOf({})); }
  };
  const send = async () => {
    setSent(body);
    let refused: Problem | undefined;
    const done = await saving.save({ id, ...body }, async (header) => {
      const a = await core.POST('/clients/{id}/registration', { params: { path: { id }, header }, body });
      if (a.error) refused = problemOf(a.error);
      return a;
    });
    if (refused?.field && !['client', 'seen'].includes(refused.field)) setPart(partOf(refused.field));
    if (!refused && draft.version > 0) void core.DELETE('/drafts/{id}', { params: { path: { id: draft.id } } });
    if (done) router.push(`/back-office/clients/${id}`);
  };
  const here = saving.problem?.field ? at(saving.problem.field) !== undefined && !last : false;
  return (
    <>
      {!saving.sent && (
        <ol className="steps" aria-label="Steps">
          {parts.map(([p, name], n) => <li key={p}><button type="button" aria-current={n === step ? 'step' : undefined} onClick={() => setPart(p)}><b>{n + 1}</b>{name}</button></li>)}
        </ol>
      )}
      <Form title={parts[step]![1]} right={right} saving={saving} hideSend={!last} wrong={!ready} fields={here ? [saving.problem!.field!] : []} onSave={() => void send()} onCancel={saving.sent ? () => router.push('/back-office/clients') : undefined}>
        {parts[step]![2]}
        <div className="row">
          <Button disabled={step === 0} onClick={() => setPart(parts[step - 1]![0])}>Back</Button>
          {!last && <Button look="main" onClick={() => setPart(parts[step + 1]![0])}>Next: {parts[step + 1]![1]}</Button>}
          <Button disabled={kept === 'busy'} onClick={() => void keep()}>Save and go on later</Button>
        </div>
        <div aria-live="polite">
          {kept === 'yes' && <Note tone="good">Kept. You find it on the list of clients. It stays there for 30 days, and only you can see it.</Note>}
          {typeof kept === 'object' && <Note tone="bad">{kept.text}</Note>}
        </div>
      </Form>
    </>
  );
}
