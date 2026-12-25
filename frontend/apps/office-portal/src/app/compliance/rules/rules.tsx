'use client';

import { useState } from 'react';
import { Chip, Details, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { needs, needsOf, risks, type Need } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { useCorrecting } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { firstForCompanies, fromsOf, withFroms, type From, type Froms, type Kind } from './levels';
import { PaymentRules } from './payments';

const right = 'clients.rule.save';
type ClientRules = Schemas['ClientRules'];
type RiskRules = Schemas['RiskRules'];

export function Rules() {
  const back = useCorrecting()?.address;
  const [open, setOpen] = useState<number>();
  const { sees } = useRights();
  const tabs = [
    ...(sees('clients.rule.view') ? [{ name: 'Risk levels', content: <Risk /> }, { name: 'Client levels', content: <Levels /> }] : []),
    ...(sees('monitoring.rule.view') ? [{ name: 'Payments', content: <PaymentRules /> }] : []),
  ];
  const place = back?.endsWith('/client-rules') ? 'Client levels' : back?.includes('/monitoring/') ? 'Payments' : 'Risk levels';
  return (
    <>
      <PageHead title="Rules" />
      <Tabs label="Rules" open={open ?? Math.max(0, tabs.findIndex((t) => t.name === place))} onOpen={setOpen} items={tabs} />
    </>
  );
}

const points: Record<keyof RiskRules['points'], string> = {
  public_office: 'A high public office', abroad: 'Citizenship or an address abroad', much_cash: 'Takes in much cash', company: 'Is a company', new_client: 'In the first twelve months', alike_name: 'A name like one on a list, but somebody else',
};

function Risk() {
  const rules = useLoad('risk rules', (signal) => core.GET('/client-risk-rules', { signal }));
  return <Loaded from={rules}>{(r) => <RiskForm key={r.version} rules={r} done={rules.again} />}</Loaded>;
}

function RiskForm({ rules, done }: { rules: RiskRules; done: () => void }) {
  const { f, set } = useForm(rules, right, '/client-risk-rules');
  const saving = useSaving(undefined, '/client-risk-rules');
  const number = (label: string, value: number, change: (n: number) => void, field: string, hint?: string) => (
    <TextField key={field} label={label} required inputMode="numeric" value={Number.isNaN(value) ? '' : String(value)} onChange={(e) => change(Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={saving.at(field)} hint={hint} />
  );
  const steps = [['low', 0, f.medium_from - 1, f.months_low], ['medium', f.medium_from, f.high_from - 1, f.months_medium], ['high', f.high_from, undefined, f.months_high]] as const;
  return (
    <Form right={right} saving={saving} fields={['medium_from', 'high_from', 'months_low', 'months_medium', 'months_high', ...Object.keys(points).map((p) => `points.${p}`)]} onSave={async () => {
      const body = { ...f, version: rules.version };
      if (await saving.save(body, (header) => core.PUT('/client-risk-rules', { params: { header }, body }))) done();
    }}>
      <Table label="Risk levels" rows={[...steps]} rowKey={([level]) => level} columns={[
        { name: 'Level', cell: ([level]) => <Chip tone={risks[level][1]}>{risks[level][0]}</Chip> },
        { name: 'Points', cell: ([, from, to]) => (to === undefined ? `${from} and more` : `${from} to ${to}`) },
        { name: 'The data are checked again', cell: ([, , , months]) => (months % 12 ? `Every ${months} months` : months === 12 ? 'Every year' : `Every ${months / 12} years`) },
      ]} />
      <h3>Points</h3>
      <Fields>{(Object.keys(points) as (keyof typeof points)[]).map((p) => number(points[p], f.points[p], (n) => set('points', { ...f.points, [p]: n }), `points.${p}`))}</Fields>
      <h3>Levels</h3>
      <Fields>
        {number('Medium from', f.medium_from, (n) => set('medium_from', n), 'medium_from', 'Points')}
        {number('High from', f.high_from, (n) => set('high_from', n), 'high_from', 'Points')}
        {number('Check low again after', f.months_low, (n) => set('months_low', n), 'months_low', 'Months')}
        {number('Check medium again after', f.months_medium, (n) => set('months_medium', n), 'months_medium', 'Months')}
        {number('Check high again after', f.months_high, (n) => set('months_high', n), 'months_high', 'Months')}
      </Fields>
      <Note>When the second person agrees, the system works out the risk of all clients again in the background. A risk that somebody set by hand stays.</Note>
    </Form>
  );
}

function Levels() {
  const rules = useLoad('client rules', (signal) => core.GET('/client-rules', { signal }));
  return <Loaded from={rules}>{(r) => <LevelsForm key={r.version} rules={r} done={rules.again} />}</Loaded>;
}

function LevelsForm({ rules, done }: { rules: ClientRules; done: () => void }) {
  const { f, set } = useForm(rules, right, '/client-rules');
  const [froms, setFroms] = useState<Record<Kind, Froms>>(() => ({ person: fromsOf(f, 'person'), company: fromsOf(f, 'company') }));
  const [companies, setCompanies] = useState(() => firstForCompanies(f));
  const saving = useSaving(undefined, '/client-rules');
  const { at } = saving;
  const number = (name: 'adult_age' | 'owner_share' | 'paper_days' | 'old_level_days' | 'group_least' | 'group_most', label: string, hint?: string) => (
    <TextField label={label} required inputMode="numeric" value={Number.isNaN(f[name]) ? '' : String(f[name])} onChange={(e) => set(name, Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={at(name)} hint={hint} />
  );
  const change = (n: number, next: Partial<ClientRules['levels'][number]>) => set('levels', f.levels.map((l, i) => (i === n ? { ...l, ...next } : l)));
  const names = f.levels.map((l, n) => ({ value: String(n + 1), name: `Level ${n + 1}, ${l.name}` }));
  const from = (need: Need, kind: Kind) => needsOf(kind).includes(need) && (
    <SelectField hideLabel label={`${needs[need][0]}, ${kind === 'person' ? 'persons' : 'companies'}`} value={froms[kind][need] ?? ''} onChange={(e) => setFroms({ ...froms, [kind]: { ...froms[kind], [need]: e.target.value as From } })}
      options={[{ value: '', name: 'Not needed' }, { value: 'all', name: 'Everybody' }, ...names.map((o) => ({ ...o, name: `From ${o.name.charAt(0).toLowerCase()}${o.name.slice(1)}` }))]} />
  );
  const wrongNeeds = ['person', 'company', ...f.levels.flatMap((_, n) => [`levels.${n}.person`, `levels.${n}.company`])].map(at).find(Boolean);
  return (
    <Form right={right} saving={saving} fields={saving.problem?.field && !['person', 'company'].includes(saving.problem.field.split('.').at(-1)!) ? [saving.problem.field] : wrongNeeds ? [saving.problem!.field!] : []} onSave={async () => {
      const body = { ...withFroms(f, froms.person, froms.company, companies), version: rules.version };
      if (await saving.save(body, (header) => core.PUT('/client-rules', { params: { header }, body }))) done();
    }}>
      <Details items={f.levels.map((l, n) => [`Level ${n + 1}, ${l.name}`, `${l.most ? `Up to ${amount(l.most)} in all accounts` : 'No limit for accounts'}, ${l.most_a_day ? `${amount(l.most_a_day)} a day` : 'no limit for a day'}`])} />
      {f.levels.map((l, n) => (
        <Fields key={n}>
          <TextField label={`Name of level ${n + 1}`} required maxLength={60} value={l.name} onChange={(e) => change(n, { name: e.target.value })} problem={at(`levels.${n}.name`)} />
          <TextField label="Most in all accounts" inputMode="decimal" value={l.most ?? ''} onChange={(e) => change(n, { most: typed(e.target.value) || undefined })} problem={at(`levels.${n}.most`)} hint="Empty for no limit" />
          <TextField label="Most taken out in a day" inputMode="decimal" value={l.most_a_day ?? ''} onChange={(e) => change(n, { most_a_day: typed(e.target.value) || undefined })} problem={at(`levels.${n}.most_a_day`)} hint="Empty for no limit" />
        </Fields>
      ))}
      <Table label="What a client needs" rows={Object.keys(needs) as Need[]} rowKey={(n) => n} columns={[
        { name: 'What', cell: (n) => needs[n][0] }, { name: 'Persons', cell: (n) => from(n, 'person') }, { name: 'Companies', cell: (n) => from(n, 'company') },
      ]} />
      {wrongNeeds && <Note tone="bad">{wrongNeeds}</Note>}
      <h3>New clients</h3>
      <Fields>
        <SelectField label="Lowest level for a new person" value={String(f.least_person)} onChange={(e) => set('least_person', Number(e.target.value))} problem={at('least_person')} options={names} />
        <SelectField label="Lowest level for a new company" value={String(f.least_company)} onChange={(e) => set('least_company', Number(e.target.value))} problem={at('least_company')} options={names} />
        <SelectField label="Companies can have" value={String(companies)} onChange={(e) => setCompanies(Number(e.target.value))} options={names.map((o, n) => ({ ...o, name: n === 2 ? `Only ${o.name.toLowerCase()}` : `${o.name} and higher` }))} />
        {number('adult_age', 'Youngest age', 'Years')}
        {number('owner_share', 'Real owner from', 'Percent of the company')}
      </Fields>
      <h3>Papers and old clients</h3>
      <Fields>
        {number('paper_days', 'Tell before a paper ends', 'Days')}
        {number('old_level_days', 'Old clients keep their level', 'Days after they came from the old system, while papers are missing')}
      </Fields>
      <h3>Groups</h3>
      <Fields>{number('group_least', 'Fewest members')}{number('group_most', 'Most members')}</Fields>
      <Note>When the second person agrees, the system works out the level of all clients again in the background.</Note>
    </Form>
  );
}
