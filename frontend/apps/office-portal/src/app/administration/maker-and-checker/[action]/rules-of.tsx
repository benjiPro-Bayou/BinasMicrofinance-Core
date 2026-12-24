'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, CheckField, Chip, Fields, FindField, Note, PageHead, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { checkersText, kindsOfCheckers } from '../../../../shared/checkers';
import { findOffices, findUsers, useForm, useLoad, useSaving } from '../../../../shared/data';
import { Can, useRights } from '../../../../shared/me';
import { newId } from '../../../../shared/new-id';
import { Form, fullTime, Loaded } from '../../../../shared/parts';
import { useMatrix } from '../../../../shared/rights';

type Rule = Schemas['ApprovalRule'];
type Check = Schemas['ApprovalCheck'];

export function RulesOf({ action }: { action: string }) {
  const rules = useLoad('rules', (signal) => core.GET('/approval-rules', { signal }));
  const [edit, setEdit] = useState<Rule | 'new'>();
  return (
    <Loaded from={rules}>{({ actions, rules: all }) => {
      const check = actions.find((a) => a.action === action);
      const list = all.filter((r) => r.action === action);
      if (!check) return <Note tone="bad">This action does not exist.</Note>;
      return (
        <>
          <PageHead title={check.text} crumb={<Link href="/administration/maker-and-checker">Maker and checker</Link>}>
            {!edit && <Can make="approvals.rule.save"><Button look="main" onClick={() => setEdit('new')}>New rule</Button></Can>}
          </PageHead>
          {check.checkers === 0 && <Note tone="bad">Nobody has the right to check this. Give it in the role matrix first.</Note>}
          {edit && <RuleForm key={edit === 'new' ? 'new' : edit.id} check={check} rule={edit === 'new' ? undefined : edit} cancel={() => setEdit(undefined)} done={() => { setEdit(undefined); rules.again(); }} />}
          <Table label="Rules" rows={list} rowKey={(r) => r.id} empty="No rule: one person with the right to check does it, at every office." columns={[
            { name: 'Offices', cell: (r) => r.office?.name ?? 'All' },
            { name: 'Who', cell: (r) => <ul className="changes">{r.steps.map((s) => <li key={s.from_amount}>{check.money && <>From <span className="num">{s.from_amount}</span>: </>}{checkersText(s.who)}</li>)}</ul> },
            { name: 'Starts', cell: (r) => fullTime(r.starts_at) },
            { name: 'Reason', cell: (r) => r.reason },
            { name: 'Status', cell: (r) => r.status === 'disabled' ? <Chip tone="off">Off</Chip> : r.counts ? <Chip tone="good">In use</Chip> : <Chip>{Date.parse(r.starts_at) > Date.now() ? 'Starts later' : 'A newer one counts'}</Chip> },
            { name: '', cell: (r) => <Can make="approvals.rule.save"><Button aria-label={`Edit the rule for ${r.office?.name ?? 'all offices'}`} onClick={() => setEdit(r)}>Edit</Button></Can> },
          ]} />
          <p className="soft">The rule of the nearest office counts: of the branch first, then of its district, then the one for all offices. Requests that wait already keep the rule they started with.</p>
        </>
      );
    }}</Loaded>
  );
}

type Who = { kind: Schemas['ApprovalWho']['kind']; role: string; user?: Choice };
type Step = { from: string; who: Who[] };

function RuleForm({ check, rule: r, cancel, done }: { check: Check; rule?: Rule; cancel: () => void; done: () => void }) {
  const [id] = useState(() => r?.id ?? newId());
  const may = useRights().makes('approvals.rule.save');
  const matrix = useMatrix();
  const { f, set } = useForm({
    office: r?.office as Choice | undefined, starts: '', then_higher: r?.then_higher ?? true, reason: r?.reason ?? '', status: r?.status ?? ('active' as const),
    lines: (r?.steps.map((s) => ({ from: s.from_amount, who: s.who.map((w) => ({ kind: w.kind, role: w.kind === 'role' ? w.id ?? '' : '', user: w.kind === 'user' && w.id ? { id: w.id, name: w.name ?? '' } : undefined })) }))
      ?? [{ from: '0', who: [{ kind: 'right', role: '' }] }]) as Step[],
  }, 'approvals.rule.save');
  const saving = useSaving();
  const { at } = saving;
  const change = (n: number, part: Partial<Step>) => set('lines', f.lines.map((s, i) => i === n ? { ...s, ...part } : s));
  const person = (n: number, x: number, part: Partial<Who>) => change(n, { who: f.lines[n]!.who.map((w, i) => i === x ? { ...w, ...part } : w) });
  const shown = f.lines.flatMap((s, n) => [`steps.${n}.from_amount`, ...s.who.map((_, x) => `steps.${n}.who.${x}.id`)]);
  return (
    <Form right="approvals.rule.save" title={r ? 'Edit the rule' : 'New rule'} saving={saving} fields={['office_id', 'reason', ...shown]} onCancel={cancel} onSave={async () => {
      const body: Schemas['ApprovalRuleInput'] = {
        version: r?.version ?? 0, action: check.action, office_id: f.office?.id, starts_at: f.starts ? new Date(f.starts).toISOString() : undefined, then_higher: f.then_higher, reason: f.reason, status: f.status,
        steps: f.lines.map((s) => ({ from_amount: s.from.replaceAll(',', '').trim() || '0', who: s.who.map((w) => ({ kind: w.kind, id: w.kind === 'role' ? w.role || undefined : w.kind === 'user' ? w.user?.id : undefined })) })),
      };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/approval-rules/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <FindField label="Office" value={f.office} onChange={(c) => set('office', c)} find={findOffices} placeholder="All offices" problem={at('office_id')} hint="With the offices below it. Empty means all" />
        <TextField label="Starts" type="datetime-local" value={f.starts} onChange={(e) => set('starts', e.target.value)} hint={r ? `Now: ${fullTime(r.starts_at)}. Empty keeps it.` : 'Empty means as soon as it is approved'} />
      </Fields>
      {f.lines.map((s, n) => (
        <fieldset key={n} className="line">
          <legend>{check.money ? `Amounts, line ${n + 1}` : 'Who checks'}</legend>
          {check.money && <Fields><TextField label="From amount" required inputMode="decimal" readOnly={n === 0} value={s.from} onChange={(e) => change(n, { from: e.target.value })} problem={at(`steps.${n}.from_amount`)} /></Fields>}
          {s.who.map((w, x) => (
            <Fields key={x}>
              <SelectField label={s.who.length > 1 ? `Person ${x + 1}` : 'Checker'} value={w.kind} onChange={(e) => person(n, x, { kind: e.target.value as Who['kind'] })} options={Object.entries(kindsOfCheckers).map(([value, name]) => ({ value, name }))} />
              {w.kind === 'role' && <SelectField label="Role" required value={w.role} onChange={(e) => person(n, x, { role: e.target.value })} problem={at(`steps.${n}.who.${x}.id`)}
                options={[{ value: '', name: 'Choose' }, ...(matrix.data?.roles.filter((o) => o.status === 'active').map((o) => ({ value: o.id, name: o.name })) ?? [])]} />}
              {w.kind === 'user' && <FindField label="Person" required value={w.user} onChange={(user) => person(n, x, { user })} find={findUsers} problem={at(`steps.${n}.who.${x}.id`)} />}
            </Fields>
          ))}
          {may && <div className="row">
            {s.who.length < 3 && <Button onClick={() => change(n, { who: [...s.who, { kind: 'right', role: '' }] })}>One more person</Button>}
            {s.who.length > 1 && <Button onClick={() => change(n, { who: s.who.slice(0, -1) })}>One person less</Button>}
            {n > 0 && <Button onClick={() => set('lines', f.lines.filter((_, i) => i !== n))}>Remove this line</Button>}
          </div>}
        </fieldset>
      ))}
      {check.money && may && f.lines.length < 5 && <div className="row"><Button onClick={() => set('lines', [...f.lines, { from: '', who: [{ kind: 'right', role: '' }] }])}>Add an amount</Button></div>}
      <CheckField label="If nobody answers in time, somebody at a higher office may" checked={f.then_higher} onChange={(e) => set('then_higher', e.target.checked)} />
      <Fields>
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
        {r && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'In use' }, { value: 'disabled', name: 'Off' }]} />}
      </Fields>
      <Card title="Good to know"><p>Each named person or role also needs the level &quot;Check&quot; for this action in the role matrix. This change needs a second person itself.</p></Card>
    </Form>
  );
}
