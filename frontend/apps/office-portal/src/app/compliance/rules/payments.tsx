'use client';

import { useState } from 'react';
import { Button, CheckField, Chip, Fields, Note, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { rules as names, type RuleKind } from '../cases/words';

const right = 'monitoring.rule.save';
type Rule = Schemas['MonitoringRule'];

/** Which fields a rule uses, and what they say about it. */
const uses: Record<RuleKind, { says: string; amount: string; percent?: string; times?: string; days?: string }> = {
  unusual: { says: 'In one day far more moves than this client usually moves', amount: 'Only from', times: 'So many times a usual day', days: 'The usual day is taken from so many days' },
  many_small: { says: 'Many cash deposits just below an amount', amount: 'Just below', percent: 'Percent below it that still count as close', times: 'So many deposits', days: 'Within so many days' },
  in_and_out: { says: 'Most of the money that came in leaves again a day or two later', amount: 'Came in, at least', percent: 'Percent of it that left', days: 'Within so many days' },
  slept: { says: 'Money leaves an account that nobody used for long', amount: 'Left, at least', days: 'Within so many days after it was woken' },
  large_cash: { says: 'Cash of one client on one day that the authority wants to know', amount: 'From' },
  hold_new: { says: 'A large amount leaves in the first days of a client', amount: 'From', days: 'So many days after the client came' },
  hold_fast: { says: 'Most of what just came in leaves', amount: 'Came in, at least', percent: 'Percent of it that leaves', days: 'Within so many days' },
  hold_slept: { says: 'Money leaves an account that was just woken', amount: 'From', days: 'So many days after it was woken' },
  hold_sent: { says: 'Somebody wants the cash shortly after the money was sent', amount: 'From', days: 'Within so many days' },
};
const holds = (r: Rule) => r.rule.startsWith('hold_');

export function PaymentRules() {
  const { makes } = useRights();
  const list = useLoad('payment rules', (signal) => core.GET('/monitoring/rules', { signal }));
  useFresh(list.again);
  const [chosen, setChosen] = useState(() => keyAfter(corrected(right, '/monitoring/rules')?.address, 'rules'));
  return (
    <Loaded from={list}>{({ items }) => {
      const one = items.find((r) => r.rule === chosen);
      const table = (label: string, rows: Rule[]) => (
        <Table label={label} rows={rows} rowKey={(r) => r.rule} columns={[
          { name: 'Rule', cell: (r) => <><strong>{names[r.rule]}</strong><br /><span className="soft">{uses[r.rule].says}</span></> }, { name: 'Amount', right: true, cell: (r) => money(r) },
          { name: 'And', cell: (r) => [r.percent !== undefined && `${r.percent}%`, r.times !== undefined && `${r.times} times`, uses[r.rule].days && some(r.days, 'day')].filter(Boolean).join(', ') },
          { name: 'Found in 30 days', right: true, cell: (r) => (holds(r) || r.rule === 'large_cash' ? '' : r.found) }, { name: 'State', cell: (r) => <Chip tone={r.active ? 'good' : 'off'}>{r.active ? 'Works' : 'Off'}</Chip> },
          { name: '', cell: (r) => makes(right) && <Button aria-label={`Change ${label}: ${names[r.rule]}`} onClick={() => setChosen(r.rule)}>Change</Button> },
        ]} />
      );
      return (
        <>
          <h2>Look afterwards</h2>
          <p className="soft">These look a few seconds after a payment. The payment is not stopped.</p>
          {table('Look afterwards', items.filter((r) => !holds(r)))}
          <h2>Stop a payment before money leaves</h2>
          <p className="soft">The payment waits until compliance answers. The teller only hears that it waits.</p>
          {table('Stop a payment', items.filter(holds))}
          {one && <Edit key={`${one.rule} ${one.version}`} of={one} done={() => { setChosen(undefined); list.again(); }} close={() => setChosen(undefined)} />}
          <Note>The amounts are samples. Compliance must set them to the law that is valid today.</Note>
          <Days />
        </>
      );
    }}</Loaded>
  );
}

function Edit({ of: r, done, close }: { of: Rule; done: () => void; close: () => void }) {
  const u = uses[r.rule];
  const { f, set } = useForm({ active: r.active, amount: r.amount, percent: r.percent ?? NaN, times: r.times ?? NaN, days: r.days, reason: '' }, right, '/monitoring/rules');
  const saving = useSaving(right, '/monitoring/rules');
  const number = (name: 'percent' | 'times' | 'days') => u[name] && (
    <TextField label={u[name]} required inputMode="numeric" value={Number.isNaN(f[name]) ? '' : String(f[name])} onChange={(e) => set(name, Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={saving.at(name)} />
  );
  return (
    <Form title={names[r.rule]} right={right} saving={saving} fields={['amount', 'percent', 'times', 'days', 'reason']} onCancel={close} onSave={async () => {
      const empty = (['percent', 'times', 'days'] as const).find((n) => u[n] && Number.isNaN(f[n]));
      if (empty) return saving.miss(empty);
      const body = { version: r.version, active: f.active, amount: typed(f.amount), percent: u.percent ? f.percent : undefined, times: u.times ? f.times : undefined, days: f.days, reason: f.reason.trim() };
      if (await saving.save({ rule: r.rule, ...body }, (header) => core.PUT('/monitoring/rules/{rule}', { params: { path: { rule: r.rule }, header }, body }))) done();
    }}>
      <p>{u.says}.</p>
      <Fields>
        <TextField label={`${u.amount}, ${r.currency}`} required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        {number('percent')}{number('times')}{number('days')}
        <TextField label="Why it changes" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint={`Until now: ${r.reason || 'nobody wrote why'}`} />
      </Fields>
      <CheckField label="Works" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
    </Form>
  );
}

function Days() {
  const days = useLoad('monitoring days', (signal) => core.GET('/monitoring/days', { signal }));
  return <Loaded from={days}>{(d) => <DaysForm key={d.version} of={d} done={days.again} />}</Loaded>;
}
function DaysForm({ of, done }: { of: Schemas['MonitoringDays']; done: () => void }) {
  const { f, set } = useForm({ alerts: of.alerts, cases: of.cases }, right, '/monitoring/days');
  const saving = useSaving(right, '/monitoring/days');
  const field = (name: 'alerts' | 'cases', label: string) => <TextField label={label} required inputMode="numeric" value={Number.isNaN(f[name]) ? '' : String(f[name])} onChange={(e) => set(name, Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={saving.at(name)} hint="Working days" />;
  return (
    <Form title="Days to answer" right={right} saving={saving} fields={['alerts', 'cases']} onSave={async () => {
      const empty = (['alerts', 'cases'] as const).find((n) => Number.isNaN(f[n]));
      if (empty) return saving.miss(empty);
      const body = { version: of.version, ...f };
      if (await saving.save(body, (header) => core.PUT('/monitoring/days', { params: { header }, body }))) done();
    }}>
      <Fields>{field('alerts', 'To decide an alert, and to report large cash')}{field('cases', 'To finish a case')}</Fields>
    </Form>
  );
}
