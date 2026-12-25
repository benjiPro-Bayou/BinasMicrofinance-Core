'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Card, Chip, Details, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useCorrecting } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving, type Header } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { FieldsOf, inWords, RowsTable, useChoices, type Choices } from '@binas/staff-web/settings/fields';
import { begin, kinds, placeOfKind, rightOf, shown, stepOf, toSend, type Description, type Item, type Result, type Values } from '@binas/staff-web/settings/kinds';

type Full = Schemas['ItemFull'];
const paths = { product: '/products', price: '/prices', risk: '/risk-rules', form: '/forms' } as const;
/** The four groups have the same operations with their own rights. */
const at = (kind: string) => paths[kinds[kind]![0]] as '/products';
const readList = (kind: string, signal: AbortSignal) => core.GET(`${at(kind)}/{kind}` as '/products/{kind}', { params: { path: { kind } }, signal });
const readOne = (kind: string, id: string, signal: AbortSignal) => core.GET(`${at(kind)}/{kind}/{id}` as '/products/{kind}/{id}', { params: { path: { kind, id } }, signal });
const tryOut = (kind: string, body: Schemas['ItemTry']) => core.POST(`${at(kind)}/{kind}/try` as '/products/{kind}/try', { params: { path: { kind } }, body });
const saveOne = (kind: string, id: string, header: Header, body: Schemas['ItemInput']) => core.PUT(`${at(kind)}/{kind}/{id}` as '/products/{kind}/{id}', { params: { path: { kind, id }, header }, body });

const status: Record<Item['status'], [string, 'good' | 'wait' | 'off']> = { draft: ['Draft', 'wait'], active: ['Active', 'good'], closed: ['Closed', 'off'] };
export const Status = ({ of }: { of: Item['status'] }) => <Chip tone={status[of][1]}>{status[of][0]}</Chip>;
const fieldsOf = (d: Description) => d.sections.flatMap((s) => s.fields);

/** All records of one kind. */
export function SettingList({ kind }: { kind: string }) {
  const list = useLoad(`list ${kind}`, (signal) => readList(kind, signal));
  const { makes } = useRights();
  return (
    <Loaded from={list}>
      {({ description: d, items, names, today }) => {
        const columns = d.columns.map((name) => fieldsOf(d).find((f) => f.name === name)!);
        return (
          <>
            {d.note && <Note>{d.note}</Note>}
            {makes(rightOf(kind, 'save')) && <div className="row"><ButtonLink look="main" href={`${placeOfKind(kind)}/new`}>New {d.name.charAt(0).toLowerCase() + d.name.slice(1)}</ButtonLink></div>}
            <Table label={d.plural} rows={items} rowKey={(i) => i.id} empty="There is none yet." columns={[
              { name: 'Name', cell: (i) => <Link href={`${placeOfKind(kind)}/${i.id}`}>{i.name}</Link> },
              ...(d.short_name ? [{ name: 'Short name', cell: (i: Item) => i.short_name }] : []),
              ...(d.group === 'product' ? [{ name: 'Code', cell: (i: Item) => <span className="num">{String(i.code).padStart(2, '0')}</span> }] : []),
              ...columns.map((f) => ({ name: f.label, right: ['amount', 'percent'].includes(f.type), cell: (i: Item) => inWords(f, i.content[f.name], names) })),
              { name: 'Status', cell: (i) => <><Status of={i.status} />{i.starts_on > today && <span className="soft"> from {fullDay(i.starts_on)}</span>}</> },
            ]} />
          </>
        );
      }}
    </Loaded>
  );
}

/** Several kinds that belong together, on one page. */
export const SettingLists = ({ title, crumb, of }: { title: string; crumb: string; of: string[] }) => (
  <>
    <PageHead title={title} crumb={crumb} />
    {of.length === 1 ? <SettingList kind={of[0]!} /> : <Tabs label={title} items={of.map((kind) => ({ name: kinds[kind]![1], content: <SettingList key={kind} kind={kind} /> }))} />}
  </>
);

const Crumb = ({ kind }: { kind: string }) => <Link href={placeOfKind(kind)}>{kinds[kind]![1]}</Link>;

export function NewSetting({ kind }: { kind: string }) {
  const list = useLoad(`new ${kind}`, (signal) => readList(kind, signal));
  return (
    <Loaded from={list}>
      {({ description, today }) => (
        <>
          <PageHead title={`New ${description.name.charAt(0).toLowerCase() + description.name.slice(1)}`} crumb={<Crumb kind={kind} />} />
          <Edit kind={kind} d={description} today={today} />
        </>
      )}
    </Loaded>
  );
}

export function Setting({ kind, id }: { kind: string; id: string }) {
  const full = useLoad(`${kind} ${id}`, (signal) => readOne(kind, id, signal));
  const correcting = useCorrecting();
  const [open, setOpen] = useState<number>();
  return (
    <Loaded from={full}>
      {(data) => {
        const now = data.versions[0]!;
        return (
          <>
            <PageHead title={now.name} crumb={<Crumb kind={kind} />}><Status of={now.status} /></PageHead>
            {now.starts_on > data.today && <Note tone="wait">This version begins on {fullDay(now.starts_on)}.{data.in_use ? ` Until then version ${data.in_use} counts.` : ''}</Note>}
            <Tabs label={data.description.name} open={open ?? (correcting?.action === rightOf(kind, 'save') ? 1 : 0)} onOpen={setOpen} items={[
              { name: 'Details', content: <Read d={data.description} item={now} names={data.names} /> },
              { name: 'Edit', content: <Edit key={now.version} kind={kind} d={data.description} today={data.today} item={now} done={() => { full.again(); setOpen(0); }} /> },
              { name: 'Versions', content: <Versions full={data} /> },
            ]} />
          </>
        );
      }}
    </Loaded>
  );
}

const Versions = ({ full }: { full: Full }) => (
  <>
    <Table label="Versions" rows={full.versions} rowKey={(v) => String(v.version)} columns={[
      { name: 'Version', cell: (v) => `${v.version}${v.version === full.in_use ? ', counts today' : ''}` },
      { name: 'From', cell: (v) => fullDay(v.starts_on) },
      { name: 'Name', cell: (v) => v.name },
      { name: 'Status', cell: (v) => <Status of={v.status} /> },
      { name: 'Different from the one before', cell: (v) => different(full, v) },
    ]} />
    <Note>A version is never changed. What began with an earlier version keeps it.</Note>
  </>
);

function different({ versions, description }: Full, v: Item) {
  const before = versions.find((o) => o.version === v.version - 1);
  if (!before) return '';
  const names = fieldsOf(description).filter((f) => JSON.stringify(v.content[f.name]) !== JSON.stringify(before.content[f.name])).map((f) => f.label);
  return names.join(', ') || 'Only the name, the day or the status';
}

/** All values, to read. */
function Read({ d, item, names }: { d: Description; item: Pick<Item, 'content' | 'used_by' | 'tested'>; names: Record<string, string> }) {
  const values = item.content as Values;
  return (
    <>
      {d.sections.map((s) => {
        const fields = shown(s.fields, values).filter((f) => f.type === 'yes_no' || values[f.name] !== undefined);
        const plain = fields.filter((f) => f.type !== 'rows');
        return (
          <div className="stack" key={s.name}>
            {(plain.length > 0 || !fields.length) && <Card title={s.name}>{plain.length ? <Details items={plain.map((f) => [f.label, inWords(f, values[f.name], names)])} /> : <p className="soft">Nothing is set here.</p>}</Card>}
            {fields.filter((f) => f.type === 'rows').map((f) => <RowsTable key={f.name} f={f} rows={values[f.name] as Values[]} names={names} />)}
          </div>
        );
      })}
      {item.tested && <Card title="Tested on a sample account"><Outcome result={item.tested.result} /></Card>}
      {item.used_by > 0 && <Note>{item.used_by === 1 ? '1 other record uses this.' : `${item.used_by} other records use this.`} It can be closed when nothing active uses it.</Note>}
    </>
  );
}

/** What the test gave. */
function Outcome({ result: { facts, columns, rows } }: { result: Result }) {
  return (
    <div className="stack">
      <Details items={facts.map((f) => [f.name, /^\d{4}-\d\d-\d\d$/.test(f.value) ? fullDay(f.value) : money(f.value)])} />
      {rows.length > 0 && <Table label={columns[0] === 'Test' ? 'Known results' : 'Sample account'} rows={rows} rowKey={(r) => r.join()} columns={columns.map((name, n) => ({ name, right: n > 0 && !['Date', 'Result', 'Matches'].includes(name), cell: (r: string[]) => (name === 'Date' ? fullDay(r[n]!) : money(r[n]!)) }))} />}
    </div>
  );
}
const money = (text: string) => (/^\d+\.\d\d+$/.test(text) ? text.replace(/\B(?=(\d{3})+(?=\.))/g, ',') : text);

function Edit(props: { kind: string; d: Description; today: string; item?: Item; done?: () => void }) {
  const choices = useChoices(props.kind, [...fieldsOf(props.d), ...props.d.sample]);
  return <Loaded from={choices}>{(c) => <EditForm {...props} choices={c} />}</Loaded>;
}

function EditForm({ kind, d, today, item, done, choices }: { kind: string; d: Description; today: string; item?: Item; done?: () => void; choices: Choices }) {
  const right = rightOf(kind, 'save');
  const [id, setId] = useState(() => item?.id ?? newId());
  const { f, set, setForm } = useForm({
    name: item?.name ?? '', short_name: item?.short_name ?? '', status: item?.status ?? ('active' as Item['status']), starts_on: today,
    content: (item ? { ...item.content } : { ...begin(fieldsOf(d)), ...(choices.currencies.length === 1 ? { currency: choices.currencies[0]!.value } : {}) }) as Values,
  }, right);
  const [sample, setSample] = useState<Values>(() => ({ ...begin(d.sample), ...Object.fromEntries(d.sample.filter((x) => x.type === 'date').map((x) => [x.name, today])) }));
  const [result, setResult] = useState<Result>();
  const [step, setStep] = useState(0);
  const saving = useSaving();
  const [tried, setTried] = useState<ReturnType<typeof problemOf>>();
  const problem = tried ?? saving.problem;
  // A product or a calculation rule has too many fields for one page, so it has steps.
  const steps = d.group === 'product' || d.sections.length > 4 ? [...d.sections.map((s) => s.name), 'Test and send'] : undefined;
  const last = !steps || step === steps.length - 1;
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);
  const goTo = (p?: { field?: string }) => {
    if (!steps || !p?.field) return;
    const n = ['name', 'short_name'].includes(p.field) ? 0 : stepOf(d, p.field);
    if (n >= 0) setStep(n);
  };
  const changed = (content: Values) => { set('content', content); setResult(undefined); };
  const body = () => ({ kind, name: f.name, short_name: d.short_name ? f.short_name : undefined, status: f.status, starts_on: f.starts_on, content: toSend(fieldsOf(d), f.content), version: item?.version ?? 0 });
  const mustTry = d.sample.length > 0 && f.status === 'active';

  const tryIt = async () => {
    setTried(undefined);
    setResult(undefined);
    let answer;
    try { answer = await tryOut(kind, { ...(item ? { id: item.id } : {}), content: body().content, sample: toSend(d.sample, sample) }); } catch { answer = { error: {} }; }
    if (answer.data) return setResult(answer.data);
    const p = problemOf(answer.error);
    setTried(p);
    goTo(p);
  };

  const head = (
    <Fields>
      <TextField label={d.group === 'product' ? 'Product name' : 'Name'} required maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
      {d.short_name && <TextField label="Short name" required maxLength={10} value={f.short_name} onChange={(e) => set('short_name', e.target.value.toUpperCase())} hint="2 to 10 letters and digits" problem={at('short_name')} />}
    </Fields>
  );
  const sections = d.sections.map((s, n) => (!steps || n === step) && (
    <div className="stack" key={s.name}>
      <h3>{s.name}</h3>
      {n === 0 && head}
      <FieldsOf fields={s.fields} values={f.content} onChange={changed} path="content." at={at} choices={choices} />
    </div>
  ));
  const seen = problem?.field && (steps ? (last ? false : stepOf(d, problem.field) === step || (step === 0 && ['name', 'short_name'].includes(problem.field))) : true);
  return (
    <>
      {steps && (
        <ol className="steps" aria-label="Steps">
          {steps.map((name, n) => <li key={name}><button type="button" aria-current={n === step ? 'step' : undefined} onClick={() => setStep(n)}><b>{n + 1}</b>{name}</button></li>)}
        </ol>
      )}
      <Form right={right} saving={{ ...saving, problem }} hideSend={!last} fields={seen ? [problem!.field!] : ['starts_on', 'status', 'tested', ...d.sample.map((x) => `sample.${x.name}`)]} onSave={async () => {
        setTried(undefined);
        if (mustTry && !result) return setTried({ ...problemOf({ code: 'test_first' }), field: 'tested' });
        const send = { ...body(), ...(mustTry && result ? { tested: { sample: toSend(d.sample, sample), result } } : {}) };
        let refused: unknown;
        const saved = await saving.save({ id, ...send }, async (header) => { const a = await saveOne(kind, id, header, send); refused = a.error; return a; });
        if (refused) goTo(problemOf(refused));
        if (saved) { if (!item) { setId(newId()); setForm((now) => ({ ...now, name: '', short_name: '' })); setResult(undefined); } done?.(); }
      }}>
        {sections}
        {last && (
          <>
            {d.sample.length > 0 && (
              <div className="stack">
                <h3>Try it on a sample account</h3>
                <FieldsOf fields={d.sample} values={sample} onChange={(v) => { setSample(v); setResult(undefined); }} path="sample." at={at} choices={choices} />
                <div className="row"><Button onClick={() => void tryIt()}>Try it</Button></div>
                <div aria-live="polite">{result ? <Outcome result={result} /> : at('tested') ? <Note tone="bad">{at('tested')}</Note> : mustTry && <Note>Before it can be active, you must see what it does. The second person sees the same result.</Note>}</div>
              </div>
            )}
            <Fields>
              <SelectField label="Status" required value={f.status} onChange={(e) => set('status', e.target.value as Item['status'])} problem={at('status')} hint={f.status === 'draft' ? 'A draft may be incomplete. Nobody can use it.' : undefined}
                options={(['draft', 'active', 'closed'] as const).filter((s) => (s === 'closed' ? item && item.status !== 'draft' : s === 'draft' ? !item || item.status === 'draft' : true)).map((value) => ({ value, name: status[value][0] }))} />
              <TextField label="Counts from" type="date" min={today} required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
            </Fields>
          </>
        )}
        {steps && (
          <div className="row">
            <Button disabled={step === 0} onClick={() => setStep(step - 1)}>Back</Button>
            {!last && <Button look="main" onClick={() => setStep(step + 1)}>Next: {steps[step + 1]}</Button>}
          </div>
        )}
      </Form>
    </>
  );
}
