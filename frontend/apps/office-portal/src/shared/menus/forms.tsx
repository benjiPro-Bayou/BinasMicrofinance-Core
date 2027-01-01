'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, ButtonLink, Card, CheckField, Chip, Fields, Note, PageHead, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { FormFields, type FormValues } from '@binas/staff-web/menus/form-fields';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { named } from '../../app/administration/integrations/words';
import { TextsField } from './texts';
import { clean, formsHome, menusHome, type Language } from './words';

type MenuForm = Schemas['MenuForm'];
type Field = Schemas['MenuField'];
const save = 'menus.form.save';
const kinds: Record<Field['kind'], string> = { text: 'Text', digits: 'Digits', money: 'Amount', date: 'Date', list: 'Choose from a list', phone: 'Phone number', found: 'Filled in by the partner', fixed: 'Always the same, not shown' };
const uses: Record<Field['use'], string> = { number: 'The number of the customer', amount: 'The amount', extra: 'A field of the partner', found: 'Only shown' };
const founds: Record<NonNullable<Field['found']>, string> = { name: 'Name', amount: 'Amount', due_on: 'Due date', period: 'Period' };
const usesOf = (kind: Field['kind']): Field['use'][] => (kind === 'found' ? ['found'] : kind === 'money' ? ['amount', 'extra'] : kind === 'text' || kind === 'digits' || kind === 'phone' ? ['number', 'extra'] : ['extra']);

/** What payers fill in for each biller. */
export function FormsList() {
  const { makes } = useRights();
  const list = useLoad('menu forms', (signal) => core.GET('/menu-forms', { signal }));
  const menus = useLoad('menus', (signal) => core.GET('/menus', { signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Forms of billers" crumb={<Link href={menusHome}>Menus</Link>}>{makes(save) && <ButtonLink look="main" href={`${formsHome}/new`}>New form</ButtonLink>}</PageHead>
      <p className="soft">As soon as a biller has a form, every channel uses it. Nothing is sent to the biller before the form is complete.</p>
      <Table label="Forms" rows={list.data?.items} rowKey={(f) => f.id} problem={list.problem?.text} empty="No form yet. Without one, a payer gives only the customer number." columns={[
        { name: 'Form', cell: (f) => <Link href={`${formsHome}/${f.id}`}>{f.name}</Link> },
        { name: 'Biller', cell: (f) => f.partner.name },
        { name: 'Fields', right: true, cell: (f) => f.fields.length },
        { name: 'In the menu of', cell: (f) => f.used.map((u) => menus.data?.items.find((m) => m.menu === u)?.name ?? u).join(', ') || 'None' },
        { name: 'Status', cell: (f) => <>{f.active ? <Chip tone="good">In use</Chip> : <Chip tone="off">Off</Chip>}{f.waits && <small> Request {f.waits.number} waits</small>}</> },
      ]} />
    </>
  );
}

const noLanguages: Language[] = [];
/** The languages of texts, the main one first. */
function useLanguages() {
  const of = useLoad('menu client-app', (signal) => core.GET('/menus/{menu}', { params: { path: { menu: 'client-app' } }, signal }));
  return of.data?.languages ?? noLanguages;
}

export function OneForm({ id }: { id: string }) {
  const now = useLoad(`menu form ${id}`, (signal) => core.GET('/menu-forms/{id}', { params: { path: { id } }, signal }));
  useFresh(now.again);
  return <Loaded from={now}>{(f) => <Builder key={f.version} of={f} done={now.again} />}</Loaded>;
}
export const NewForm = () => <Builder done={() => undefined} />;

const first: Field[] = [{ key: 'number', kind: 'digits', use: 'number', labels: {}, needed: true }];

function Builder({ of, done }: { of?: MenuForm; done: () => void }) {
  const router = useRouter();
  const [id] = useState(() => of?.id ?? newId());
  const languages = useLanguages();
  const partners = useLoad('partners', (signal) => core.GET('/partners', { signal }));
  const { f, set } = useForm({ name: of?.name ?? '', partner_id: of?.partner.id ?? '', titles: of?.titles ?? {}, confirm: of?.confirm ?? {}, fields: of?.fields ?? first, active: of?.active ?? true }, save);
  const saving = useSaving();
  const field = (n: number, next: Partial<Field>) => set('fields', f.fields.map((x, i) => (i === n ? { ...x, ...next } : x)));
  const move = (n: number, by: number) => { const list = [...f.fields]; const [x] = list.splice(n, 1); list.splice(n + by, 0, x!); set('fields', list); };
  const add = () => { let n = f.fields.length + 1; while (f.fields.some((x) => x.key === `field_${n}`)) n++; set('fields', [...f.fields, { key: `field_${n}`, kind: 'text', use: 'extra', labels: {}, needed: true }]); };
  const body = { version: of?.version ?? 0, name: f.name.trim(), partner_id: f.partner_id, titles: clean(f.titles), confirm: clean(f.confirm), fields: f.fields.map(tidyField), active: f.active };
  return (
    <>
      <PageHead title={of?.name ?? 'New form'} crumb={<Link href={formsHome}>Forms of billers</Link>} />
      {of?.waits && <Note tone="wait">Request {of.waits.number} about this form waits for a second person.</Note>}
      <div className="home">
        <Form right={save} title="Form" saving={saving} fields={['name', 'partner_id', 'titles', 'confirm', 'fields', 'fields.']} onSave={async () => {
          const empty = !body.name ? 'name' : !body.partner_id ? 'partner_id' : undefined;
          if (empty) return saving.miss(empty);
          if (await saving.save({ id, ...body }, (header) => core.PUT('/menu-forms/{id}', { params: { path: { id }, header }, body }))) { if (of) done(); else router.push(`${formsHome}/${id}`); }
        }}>
          <Fields>
            <TextField label="Name for staff" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
            <SelectField label="Biller" required disabled={!!of} value={f.partner_id} onChange={(e) => set('partner_id', e.target.value)} problem={saving.at('partner_id')} options={[{ value: '', name: 'Choose' }, ...(partners.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} />
          </Fields>
          <TextsField label="Title" languages={languages} value={f.titles} onChange={(t) => set('titles', t)} problem={saving.at('titles')} required most={60} />
          {saving.at('fields') && <Note tone="bad">{saving.at('fields')}</Note>}
          {f.fields.map((x, n) => <OneField key={x.key} x={x} n={n} last={n === f.fields.length - 1} languages={languages} set={(next) => field(n, next)} move={(by) => move(n, by)} remove={() => set('fields', f.fields.filter((_, i) => i !== n))} at={(name) => saving.at(`fields.${n}.${name}`)} within={saving.within(`fields.${n}.choices`)} />)}
          <div className="row"><Button onClick={add}>Add a field</Button></div>
          <TextsField label="Question before the yes" languages={languages} value={f.confirm} onChange={(t) => set('confirm', t)} problem={saving.at('confirm')} required hint={`For example: Pay {amount} for {${f.fields[0]?.key ?? 'number'}}? Between { and } stands the key of a field.`} />
          <CheckField label="In use" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
        </Form>
        <Try form={body} />
      </div>
    </>
  );
}

/** Only what belongs to the kind and the use of a field. */
const tidyField = (x: Field): Field => ({
  key: x.key, kind: x.kind, use: x.use, labels: clean(x.labels), needed: x.needed, help: x.help && Object.keys(clean(x.help)).length ? clean(x.help) : undefined,
  least: ['text', 'digits'].includes(x.kind) ? x.least : undefined, most: ['text', 'digits'].includes(x.kind) ? x.most : undefined,
  choices: x.kind === 'list' ? (x.choices ?? []).map((c) => ({ value: c.value.trim(), labels: clean(c.labels) })) : undefined,
  theirs: x.use === 'extra' ? x.theirs ?? '' : undefined, fixed: x.kind === 'fixed' ? x.fixed ?? '' : undefined, found: x.kind === 'found' ? x.found ?? 'name' : undefined,
});

function OneField({ x, n, last, languages, set, move, remove, at, within }: {
  x: Field; n: number; last: boolean; languages: Language[]; set: (next: Partial<Field>) => void; move: (by: number) => void; remove: () => void; at: (name: string) => string | undefined; within?: string;
}) {
  const number = (text: string) => Number(text.replace(/\D/g, '')) || undefined;
  const choices = x.choices ?? [];
  const main = languages[0]?.language ?? 'en';
  return (
    <fieldset className="rows">
      <legend>Field {n + 1}: {x.labels[main] || x.key}</legend>
      <TextsField label="Label" languages={languages} value={x.labels} onChange={(labels) => set({ labels })} problem={at('labels')} required most={60} />
      <Fields>
        <SelectField label="Kind" value={x.kind} onChange={(e) => { const kind = e.target.value as Field['kind']; const may = usesOf(kind); set({ kind, use: may.includes(x.use) ? x.use : may[0] }); }} options={named(kinds)} problem={at('kind')} />
        {usesOf(x.kind).length > 1 && <SelectField label="Is" value={x.use} onChange={(e) => set({ use: e.target.value as Field['use'] })} options={usesOf(x.kind).map((value) => ({ value, name: uses[value] }))} problem={at('use')} />}
        {x.use === 'extra' && <TextField label="Where it stands at the partner" required maxLength={200} value={x.theirs ?? ''} onChange={(e) => set({ theirs: e.target.value })} problem={at('theirs')} hint="Such as data.year" />}
        {x.kind === 'fixed' && <TextField label="What the partner gets" required maxLength={200} value={x.fixed ?? ''} onChange={(e) => set({ fixed: e.target.value })} problem={at('fixed')} />}
        {x.kind === 'found' && <SelectField label="Shows of the bill" value={x.found ?? 'name'} onChange={(e) => set({ found: e.target.value as Field['found'] })} options={named(founds)} problem={at('found')} />}
        {(x.kind === 'text' || x.kind === 'digits') && <TextField label="Shortest" inputMode="numeric" value={x.least ?? ''} onChange={(e) => set({ least: number(e.target.value) })} />}
        {(x.kind === 'text' || x.kind === 'digits') && <TextField label="Longest" inputMode="numeric" value={x.most ?? ''} onChange={(e) => set({ most: number(e.target.value) })} problem={at('most')} />}
        {x.kind !== 'found' && x.kind !== 'fixed' && <TextField label="Help" maxLength={200} value={x.help?.[main] ?? ''} onChange={(e) => set({ help: { ...x.help, [main]: e.target.value } })} problem={at('help')} />}
      </Fields>
      <p className="soft">Key in the question before the yes: {`{${x.key}}`}</p>
      {x.kind === 'list' && (
        <>
          {choices.map((c, i) => (
            <div key={i} className="rows-one">
              <TextsField label={`Choice ${i + 1}`} languages={languages} value={c.labels} onChange={(labels) => set({ choices: choices.map((o, k) => (k === i ? { ...o, labels } : o)) })} required most={60} />
              <Fields><TextField label={`What the partner gets for choice ${i + 1}`} required maxLength={100} value={c.value} onChange={(e) => set({ choices: choices.map((o, k) => (k === i ? { ...o, value: e.target.value } : o)) })} /></Fields>
              <div className="row"><Button onClick={() => set({ choices: choices.filter((_, k) => k !== i) })}>Remove choice {i + 1}</Button></div>
            </div>
          ))}
          {within && <Note tone="bad">{within}</Note>}
          <div className="row"><Button onClick={() => set({ choices: [...choices, { value: '', labels: {} }] })}>Add a choice</Button></div>
        </>
      )}
      {x.kind !== 'found' && x.kind !== 'fixed' && <CheckField label="Must be filled in" checked={x.needed} onChange={(e) => set({ needed: e.target.checked })} />}
      <div className="row">
        <Button disabled={n === 0} onClick={() => move(-1)}>Move field {n + 1} up</Button>
        <Button disabled={last} onClick={() => move(1)}>Move field {n + 1} down</Button>
        <Button onClick={remove}>Remove field {n + 1}</Button>
      </div>
    </fieldset>
  );
}

/** Fills the form in without sending anything to the biller. */
function Try({ form }: { form: Schemas['MenuFormInput'] }) {
  const [values, setValues] = useState<FormValues>({});
  const [answer, setAnswer] = useState<{ done?: Schemas['MenuFormTried']; problem?: Problem }>({});
  const fields = form.fields;
  async function run() {
    const known = Object.fromEntries(Object.entries(values).filter(([k, v]) => v.trim() && fields.some((x) => x.key === k && x.kind !== 'found' && x.kind !== 'fixed')));
    try { const { data, error } = await core.POST('/menu-forms/try', { body: { form, values: known } }); setAnswer({ done: data, problem: data ? undefined : problemOf(error) }); } catch { setAnswer({ problem: problemOf({}) }); }
  }
  const { done, problem } = answer;
  return (
    <Card title="Try it">
      <p className="soft">This sends nothing to the biller.</p>
      <Fields><FormFields fields={fields} values={values} set={(key, v) => { setValues((now) => ({ ...now, [key]: v })); setAnswer({}); }} problem={(field) => (problem?.field === field ? problem.text : undefined)} /></Fields>
      <div className="row"><Button onClick={run}>Check the form</Button></div>
      {problem && !problem.field?.startsWith('values.') && <Note tone="bad">{problem.text}</Note>}
      {done && (
        <>
          <Note tone="good">{done.confirm}</Note>
          <Table label="What the biller gets besides the number" rows={done.sent} rowKey={(s) => s.theirs} empty="Only the number of the customer." columns={[{ name: 'Field', cell: (s) => s.name }, { name: 'At the partner', cell: (s) => s.theirs }, { name: 'Value', cell: (s) => s.value }]} />
        </>
      )}
    </Card>
  );
}
