'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Details, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useForm, useLoad, useSaving } from '../../../../shared/data';
import { checks, example, hides, inGroups, kinds, mayHold, mayRun, partNames, partsText, room, runnings, sum, usualLength, type Format, type Kind, type Part } from '../../../../shared/numbers';
import { Form, fullDay, Loaded } from '../../../../shared/parts';
import { problemOf } from '../../../../shared/problems';

type Full = Schemas['NumberKindFull'];
const options = <K extends string>(names: Record<K, string>, some = Object.keys(names) as K[]) => some.map((value) => ({ value, name: names[value] }));
const count = (n: number) => n.toLocaleString('en');

export function NumberFormat({ kind }: { kind: Kind }) {
  const full = useLoad(kind, (signal) => core.GET('/number-formats/{kind}', { params: { path: { kind } }, signal }));
  return (
    <>
      <PageHead title={`${kinds[kind]} number`} crumb={<Link href="/administration/account-numbers">Account numbers</Link>} />
      <Loaded from={full}>{(data) => (
        <Tabs label="Account number" items={[
          { name: 'Format', content: <Build key={data.row.version} kind={kind} full={data} again={full.again} /> },
          { name: 'Try a number', content: <Try kind={kind} /> },
          { name: 'All formats', content: <Earlier full={data} /> },
        ]} />
      )}</Loaded>
    </>
  );
}

const nothing: Omit<Format, 'version' | 'starts_on'> = {
  length: 7, characters: 'digits', parts: [{ kind: 'running', length: 6 }, { kind: 'check', length: 1 }], running: 'never', first: 1, check: 'luhn', groups: [7], hide: 'nothing', planned: 100_000, warn: 10_000,
};

function Build({ kind, full, again }: { kind: Kind; full: Full; again: () => void }) {
  const { today } = full;
  const newest = full.formats[0]?.format;
  const { f, set, setForm } = useForm({ ...(newest ?? { ...nothing, running: mayRun[kind][0]! }), starts_on: today }, 'numbers.format.save');
  const [groups, setGroups] = useState(() => f.groups.join(' '));
  const saving = useSaving();
  const { at } = saving;
  const parts = f.parts;
  const change = (n: number, to: Partial<Part>) => set('parts', parts.map((p, i) => (i === n ? { ...p, ...to } : p)));
  const move = (n: number) => set('parts', parts.map((p, i) => (i === n - 1 ? parts[n]! : i === n ? parts[n - 1]! : p)));
  const free = mayHold[kind].filter((k) => k === 'fixed' || !parts.some((p) => p.kind === k));
  const together = sum(parts.map((p) => p.length));
  const pieces = example(f, today);
  const office = parts.find((p) => p.kind === 'office');
  const left = full.row.room;
  const whole = (text: string) => (text === '' ? NaN : Math.trunc(Number(text)));
  const shown = (n: number) => (Number.isNaN(n) ? '' : n);
  const numbers = [f.length, f.first, f.planned, f.warn, ...parts.map((p) => p.length)];
  return (
    <>
      <Card title={newest ? 'How it looks' : 'No format yet'}>
        <ul className="number-parts" aria-label="Example">
          {parts.map((p, n) => <li key={n}><strong className="num">{pieces[n]}</strong><b>{partNames[p.kind]}</b><span>{p.length || 0} {p.length === 1 ? 'digit' : ['fixed', 'currency', 'country'].includes(p.kind) ? 'signs' : 'digits'}</span></li>)}
        </ul>
        <p>Shown as <span className="num">{inGroups(pieces.join(''), f.groups)}</span></p>
        <Details items={[
          ['Parts add up to', `${together} of ${f.length || 0}`],
          ...(office ? [['Offices possible', count(10 ** (office.length || 0) - 1)], ['Highest office code', count(full.highest_office_code)]] as [string, string][] : []),
          ['Room before it starts again', count(room(f))],
          ...(left ? [[left.office ? `Fewest left, in ${left.office.name}` : 'Left now', count(left.left)]] as [string, string][] : []),
        ]} />
      </Card>
      {full.row.planned && <Note tone="wait">A new format begins on {fullDay(full.row.planned.format.starts_on)}. The form shows it. If you save another one, it takes its place.</Note>}
      <Form right="numbers.format.save" title={newest ? 'New format' : 'First format'} saving={saving} fields={['length', 'characters', 'running', 'first', 'check', 'groups', 'hide', 'planned', 'warn', 'starts_on', 'parts']} wrong={numbers.some(Number.isNaN)} onSave={async () => {
        const body = { ...f, parts: parts.map((p) => (p.kind === 'fixed' ? p : { kind: p.kind, length: p.length })), version: full.row.version };
        if (await saving.save({ kind, ...body }, (header) => core.PUT('/number-formats/{kind}', { params: { path: { kind }, header }, body }))) again();
      }}>
        <h3>Parts, from left to right</h3>
        {parts.map((p, n) => (
          <div className="entry-line" role="group" aria-label={`Part ${n + 1}, ${partNames[p.kind]}`} key={n}>
            <SelectField label="Part" value={p.kind} onChange={(e) => { const to = e.target.value as Part['kind']; change(n, { kind: to, length: usualLength[to], text: undefined }); }} options={options(partNames, mayHold[kind].filter((k) => k === p.kind || free.includes(k)))} />
            {p.kind === 'fixed'
              ? <TextField label="Text" required maxLength={20} value={p.text ?? ''} onChange={(e) => { const text = e.target.value.toUpperCase(); change(n, { text, length: text.length }); }} />
              : <TextField label="Length" type="number" min={1} max={20} required value={shown(p.length)} onChange={(e) => change(n, { length: whole(e.target.value) })} />}
            <div className="row">
              <Button disabled={n === 0} aria-label={`Move ${partNames[p.kind]} to the left`} onClick={() => move(n)}>To the left</Button>
              <Button disabled={parts.length === 1} aria-label={`Remove ${partNames[p.kind]}`} onClick={() => set('parts', parts.filter((_, i) => i !== n))}>Remove</Button>
            </div>
          </div>
        ))}
        {at('parts') && <Note tone="bad">{at('parts')}</Note>}
        <div className="row"><Button disabled={!free.length || parts.length > 9} onClick={() => set('parts', [...parts, { kind: free[0]!, length: usualLength[free[0]!] }])}>Add a part</Button></div>
        <Fields>
          <TextField label="Length" type="number" min={4} max={34} required value={shown(f.length)} onChange={(e) => set('length', whole(e.target.value))} problem={at('length')} hint={together === f.length ? 'The parts fit' : `The parts add up to ${together}`} />
          <SelectField label="Characters" required value={f.characters} onChange={(e) => set('characters', e.target.value as Format['characters'])} problem={at('characters')} options={[{ value: 'digits', name: 'Digits only' }, { value: 'letters', name: 'Letters and digits' }]} />
          <SelectField label="Running number is" required value={f.running} onChange={(e) => set('running', e.target.value as Format['running'])} problem={at('running')} options={options(runnings, mayRun[kind])} />
          <TextField label="First number" type="number" min={1} required value={shown(f.first)} onChange={(e) => set('first', whole(e.target.value))} problem={at('first')} />
          <SelectField label="Check digit" required value={f.check} onChange={(e) => {
            const check = e.target.value as Format['check'];
            const length = check === 'mod97' ? 2 : 1;
            const with_ = parts.some((p) => p.kind === 'check') ? parts : [...parts, { kind: 'check' as const, length }];
            setForm((now) => ({ ...now, check, parts: check === 'none' ? parts.filter((p) => p.kind !== 'check') : with_.map((p) => (p.kind === 'check' ? { ...p, length } : p)) }));
          }} problem={at('check')} options={options(checks)} />
          <TextField label="Show in groups" required inputMode="numeric" value={groups} onChange={(e) => { setGroups(e.target.value); set('groups', e.target.value.split(/\D+/).filter(Boolean).map(Number).filter((n) => n > 0)); }} problem={at('groups')} hint="For example 4 2 6 1" />
          <SelectField label="Hide on screen" required value={f.hide} onChange={(e) => set('hide', e.target.value as Format['hide'])} problem={at('hide')} options={options(hides)} />
          <TextField label="Planned numbers" type="number" min={1} required value={shown(f.planned)} onChange={(e) => set('planned', whole(e.target.value))} problem={at('planned')} hint="At most so many before the running number starts again" />
          <TextField label="Warn when left" type="number" min={0} required value={shown(f.warn)} onChange={(e) => set('warn', whole(e.target.value))} problem={at('warn')} />
          <TextField label="Use from" type="date" min={today} required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
        </Fields>
        <Note>Used only for new accounts. A number is never used twice, and the code of a closed office is not given to another one.</Note>
      </Form>
    </>
  );
}

const results: Record<Schemas['NumberTried']['result'], [boolean, string]> = {
  right: [true, 'This number is right.'],
  old: [true, 'This is the number of an old system. It finds its account.'],
  length: [false, 'This number does not have the right length.'],
  characters: [false, 'This number has signs that do not belong in it.'],
  check: [false, 'The check digit does not fit. A digit is wrong.'],
  part: [false, 'A part is wrong. No office has this code, or a part is empty.'],
};

function Try({ kind }: { kind: Kind }) {
  const [number, setNumber] = useState('');
  const [answer, setAnswer] = useState<Schemas['NumberTried']>();
  const [problem, setProblem] = useState<string>();
  const [good, text] = answer ? results[answer.result] : [false, ''];
  return (
    <form noValidate onSubmit={async (e) => {
      e.preventDefault();
      setAnswer(undefined);
      setProblem(undefined);
      if (!number.trim()) return setProblem(problemOf({ code: 'field_missing' }).text);
      try {
        const got = await core.GET('/number-formats/{kind}/try', { params: { path: { kind }, query: { number } } });
        if (got.data) setAnswer(got.data); else setProblem(problemOf(got.error).text);
      } catch { setProblem(problemOf({}).text); }
    }}>
      <Card title="Try a number">
        <Fields><TextField label="Number" required maxLength={50} autoComplete="off" value={number} onChange={(e) => { setNumber(e.target.value); setAnswer(undefined); }} problem={problem} /></Fields>
        <div className="row"><Button look="main" type="submit">Check it</Button></div>
        <div aria-live="polite">{answer && <Note tone={good ? 'good' : 'bad'}>{text} {answer.result === 'right' && (answer.known ? 'It was given already.' : 'Nobody has it yet.')} {answer.shown && <span className="num">On the screen: {answer.hidden}</span>}</Note>}</div>
      </Card>
    </form>
  );
}

const Earlier = ({ full }: { full: Full }) => (
  <Table label="All formats" rows={full.formats} rowKey={(f) => String(f.format.version)} empty="There is no format yet." columns={[
    { name: 'Used from', cell: ({ format: f }) => fullDay(f.starts_on) },
    { name: 'Length', cell: ({ format: f }) => f.length },
    { name: 'Parts', cell: ({ format: f }) => partsText(f.parts) },
    { name: 'Example', cell: (f) => <span className="num">{f.shown}</span> },
    { name: 'Check digit', cell: ({ format: f }) => checks[f.check] },
  ]} />
);
