'use client';

import { useMemo, useState } from 'react';
import { Button, CheckField, Fields, Figures, FindField, Note, Pills, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { FilesField } from '@binas/staff-web/clients/files';
import { clientsOf, findClients, findGroups } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { findStaff, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { newMember, partOf, toInput, withMembers, type Entry, type Kind, type Member, type Part } from './entry';
import { Checks, Loans, Schedule } from '@binas/staff-web/loans/parts';
import { answers, some } from '@binas/staff-web/loans/words';

const right = 'loans.application.save';
type Products = Schemas['CalculatorProductList'];
type Lists = Record<string, string[]>;
type Work = { e: Entry; change: (next: Partial<Entry> | ((now: Entry) => Partial<Entry>)) => void; lists: Lists; at: (field: string) => string | undefined };

/** The whole application, step by step. The last step shows the payments and the checks before it is sent. */
export function ApplicationForm({ id, version, first, products, close, done }: { id: string; version: number; first: Entry; products: Products; close: () => void; done: () => void }) {
  const [e, setE] = useState(first);
  const [part, setPart] = useState<Part>('client');
  const [checked, setChecked] = useState<{ of: string; data?: Schemas['LoanApplicationChecked']; problem?: Problem }>();
  const [busy, setBusy] = useState(false);
  const saving = useSaving();
  const { data: form } = useLoad('application form', (signal) => core.GET('/loan-applications/form', { signal }));
  const body = useMemo(() => toInput(e, version), [e, version]);
  const key = JSON.stringify(body);
  const now = checked?.of === key ? checked : undefined;
  const change: Work['change'] = (next) => setE((old) => ({ ...old, ...(typeof next === 'function' ? next(old) : next) }));
  const problem = saving.problem ?? now?.problem;
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);
  const work: Work = { e, change, lists: form?.lists ?? {}, at };
  const product = products.items.find((p) => p.id === e.product);

  const check = async () => {
    setPart('review');
    setBusy(true);
    let got: { data?: Schemas['LoanApplicationChecked']; error?: unknown };
    try { got = await core.POST('/loan-applications/check', { body }); } catch { got = { error: {} }; }
    setBusy(false);
    setChecked({ of: key, data: got.data, problem: got.error === undefined ? undefined : problemOf(got.error) });
  };
  const steps: [Part, string, React.ReactNode][] = [
    ['client', 'Client and product', <Who key="client" {...work} products={products} fixed={version > 0} />],
    ['terms', 'Amount and income', <Terms key="terms" {...work} product={product} />],
    ['security', 'Guarantors and security', <Behind key="security" {...work} />],
    ['more', 'Papers', <More key="more" {...work} id={id} saved={first.files.map((f) => f.id)} />],
    ['review', 'Check and send', <Review key="review" busy={busy} result={now?.data} problem={now?.problem} again={() => void check()} open={setPart} />],
  ];
  const step = steps.findIndex(([p]) => p === part);
  const go = (to: Part) => (to === 'review' ? void check() : setPart(to));
  const elsewhere = problem?.field !== undefined && partOf(problem.field) === part && part !== 'review';
  return (
    <>
      <Members e={e} change={change} />
      {!saving.sent && (
        <ol className="steps" aria-label="Steps">
          {steps.map(([p, name], n) => <li key={p}><button type="button" aria-current={n === step ? 'step' : undefined} onClick={() => go(p)}><b>{n + 1}</b>{name}</button></li>)}
        </ol>
      )}
      <Form title={steps[step]![1]} right={right} saving={saving} hideSend={part !== 'review'} wrong={!now?.data} fields={elsewhere ? [problem!.field!] : []} onCancel={close} onSave={async () => {
        let refused: Problem | undefined;
        const saved = await saving.save({ id, ...body }, async (header) => {
          const a = await core.PUT('/loan-applications/{id}', { params: { path: { id }, header }, body });
          if (a.error) refused = problemOf(a.error);
          return a;
        });
        if (refused?.field) setPart(partOf(refused.field));
        if (saved) done();
      }}>
        {steps[step]![2]}
        <div className="row">
          <Button disabled={step === 0} onClick={() => setPart(steps[step - 1]![0])}>Back</Button>
          {part !== 'review' && <Button look="main" onClick={() => go(steps[step + 1]![0])}>Next: {steps[step + 1]![1]}</Button>}
        </div>
      </Form>
    </>
  );
}

/** Reads who can take a loan with the chosen client: the client or the members of the group. */
function Members({ e, change }: Pick<Work, 'e' | 'change'>) {
  const group = e.kind === 'group';
  const id = e.client?.id;
  useLoad(`who ${group} ${id}`, async (signal) => {
    if (!id) return {};
    if (group) {
      const { data, error } = await core.GET('/groups/{id}', { params: { path: { id } }, signal });
      if (data && !signal.aborted) {
        const all = data.members.map((m) => ({ id: m.id, name: m.name, note: m.number }));
        change((now) => ({ members: withMembers(now, all) }));
      }
      return { data: true, error };
    }
    const { data, error } = await core.GET('/clients/{id}', { params: { path: { id } }, signal });
    if (data && !signal.aborted) {
      const { monthly_income: income = '', monthly_expenses: expenses = '' } = data.details.work ?? {};
      const { staff } = data.client;
      change((now) => (now.members.length ? {} : { members: [{ ...newMember({ id, name: data.client.name }), income, expenses }], officer: now.officer ?? staff }));
    }
    return { data: true, error };
  });
  return null;
}

const choose = (list: string[] | undefined, now: string) => [{ value: '', name: 'Choose' }, ...(list ?? []).map((value) => ({ value, name: value })), ...(now && !list?.includes(now) ? [{ value: now, name: now }] : [])];
/** A choice when the institution has a list, and a free text when not. */
function Listed({ list, ...rest }: { list?: string[]; label: string; value: string; onChange: (value: string) => void; problem?: string; hint?: string; required?: boolean }) {
  const { onChange, ...named } = rest;
  return list ? <SelectField {...named} onChange={(x) => onChange(x.target.value)} options={choose(list, rest.value)} /> : <TextField {...named} maxLength={60} onChange={(x) => onChange(x.target.value)} />;
}
const Money = ({ label, value, onChange, ...rest }: { label: string; value: string; onChange: (value: string) => void; problem?: string; hint?: string; required?: boolean }) => (
  <TextField label={label} inputMode="decimal" autoComplete="off" value={value} onChange={(x) => onChange(x.target.value)} {...rest} />
);

function Who({ e, change, at, products, fixed }: Work & { products: Products; fixed: boolean }) {
  return (
    <>
      {!fixed && <Pills label="Who asks" value={e.kind} onChange={(kind: Kind) => change({ kind, client: undefined, members: [], replaces: [] })} options={[{ value: 'person', name: 'Person' }, { value: 'company', name: 'Company' }, { value: 'group', name: 'Group' }]} />}
      <Fields>
        {fixed ? <TextField label="Client" value={e.client?.name ?? ''} disabled hint="Make a new application for another client" />
          : <FindField key={e.kind} label={e.kind === 'group' ? 'Group' : 'Client'} required value={e.client} onChange={(client) => change({ client, members: [], replaces: [] })} find={e.kind === 'group' ? findGroups('group') : findClients(e.kind)} problem={at('client_id')} hint={e.kind === 'group' ? 'Each member gets an own loan' : 'Name, number, phone or paper'} />}
        <SelectField label="Product" required value={e.product} onChange={(x) => change({ product: x.target.value, count: '', rate: '' })} problem={at('product_id')} options={[{ value: '', name: 'Choose' }, ...products.items.map((p) => ({ value: p.id, name: `${p.name}, ${p.currency}` }))]} />
        <FindField label="Loan officer" required value={e.officer} onChange={(officer) => change({ officer })} find={findStaff} problem={at('officer_id')} />
      </Fields>
    </>
  );
}

const between = (least?: string | number, most?: string | number) => (least !== undefined && most !== undefined ? `${amount(String(least))} to ${amount(String(most))}` : undefined);

function Terms({ e, change, lists, at, product: p }: Work & { product?: Products['items'][number] }) {
  const set = (id: string, next: Partial<Member>) => change({ members: e.members.map((m) => (m.client.id === id ? { ...m, ...next } : m)) });
  const sent = e.members.filter((m) => m.takes);
  const group = e.kind === 'group';
  const { sees } = useRights();
  return (
    <>
      {!e.members.length && <Note>{e.client ? 'This group has no members yet.' : 'Choose the client first.'}</Note>}
      {at('members') && <Note tone="bad">{at('members')}</Note>}
      {e.members.map((m) => {
        const here = (name: string) => (m.takes ? at(`members.${sent.indexOf(m)}.${name}`) : undefined);
        return (
          <div className="rows-one" role="group" aria-label={m.client.name} key={m.client.id}>
            {group && <CheckField label={`${m.client.name} takes a loan`} checked={m.takes} onChange={(x) => set(m.client.id, { takes: x.target.checked })} />}
            {here('client_id') && <Note tone="bad">{here('client_id')}</Note>}
            {m.takes && (
              <Fields>
                <Money label={`Amount${p ? `, ${p.currency}` : ''}`} required value={m.amount} onChange={(v) => set(m.client.id, { amount: v })} problem={here('amount')} hint={p && between(p.amount_least, p.amount_most)} />
                <Listed label="Purpose" list={lists.purpose} value={m.purpose} onChange={(v) => set(m.client.id, { purpose: v })} problem={here('purpose')} />
                <Money label="Income a month" value={m.income} onChange={(v) => set(m.client.id, { income: v })} problem={here('income')} hint="Of the household or the business" />
                <Money label="Expenses a month" value={m.expenses} onChange={(v) => set(m.client.id, { expenses: v })} problem={here('expenses')} />
                <Money label="Paid for loans at others" value={m.other_loans} onChange={(v) => set(m.client.id, { other_loans: v })} problem={here('other_loans')} hint="Each month" />
                <TextField label="Client allows the credit bureau on" type="date" value={m.bureau_agreed_on} onChange={(x) => set(m.client.id, { bureau_agreed_on: x.target.value })} problem={here('bureau_agreed_on')} hint="Nobody asks the bureau before this yes" />
                {(m.bureau_agreed_on || m.bureau_says || here('bureau_asked_on')) && <TextField label="Credit bureau answered on" type="date" value={m.bureau_asked_on} onChange={(x) => set(m.client.id, { bureau_asked_on: x.target.value })} problem={here('bureau_asked_on')} />}
                {(m.bureau_agreed_on || m.bureau_says) && <TextField label="Answer of the credit bureau" maxLength={500} value={m.bureau_says} onChange={(x) => set(m.client.id, { bureau_says: x.target.value })} problem={here('bureau_says')} hint="Add the report under Papers" />}
              </Fields>
            )}
          </div>
        );
      })}
      <h3>{group ? 'The same for all members' : 'Time and interest'}</h3>
      <Fields>
        <TextField label="Number of payments" inputMode="numeric" autoComplete="off" value={e.count} onChange={(x) => change({ count: x.target.value.replace(/\D/g, '').slice(0, 3) })} problem={at('count')} hint={p ? `Empty: ${p.count_usual}, the usual one` : 'Empty: the usual number'} />
        {(!p || p.rate_kind === 'fixed') && <Money label={p?.rate_per === 'month' ? 'Interest % a month' : 'Interest % a year'} value={e.rate} onChange={(rate) => change({ rate })} problem={at('rate')} hint={p?.rate_usual ? `Empty: ${p.rate_usual}, the usual rate` : 'Empty: the usual rate'} />}
        <TextField label="Paid out on" type="date" required value={e.payout} onChange={(x) => change({ payout: x.target.value })} problem={at('payout_on')} hint="The expected day" />
        <TextField label="First payment" type="date" value={e.first} onChange={(x) => change({ first: x.target.value })} problem={at('first_on')} hint="Empty: one period later" />
      </Fields>
      {e.client && sees('loans.account.view') && <Older e={e} change={change} at={at} client={e.client.id} />}
    </>
  );
}

/** Running loans that are paid back with the new one: more money, other terms, or several loans in one. */
function Older({ e, change, at, client }: Pick<Work, 'e' | 'change' | 'at'> & { client: string }) {
  const list = useLoad(`loans of ${client}`, (signal) => core.GET('/loans', { params: { query: { client, status: 'active', limit: 50 } }, signal }));
  const own = list.data?.items.filter((l) => e.members.some((m) => m.takes && m.client.id === l.client.id)) ?? [];
  if (!own.length) return null;
  return (
    <fieldset className="rows">
      <legend>Older loans that this one pays back</legend>
      <p className="soft">They end on the day of the payout, from the savings account that gets the new money.</p>
      {own.map((l) => (
        <div key={l.id}>
          <CheckField label={`${l.number}, ${l.product.name}${e.kind === 'group' ? `, ${l.client.name}` : ''}, ${l.currency} ${amount(l.balance)}${l.late_days ? `, ${some(l.late_days, 'day')} late` : ''}`} checked={e.replaces.includes(l.id)}
            onChange={(x) => change({ replaces: x.target.checked ? [...e.replaces, l.id] : e.replaces.filter((id) => id !== l.id) })} />
          {at(`replaces.${e.replaces.indexOf(l.id)}`) && <Note tone="bad">{at(`replaces.${e.replaces.indexOf(l.id)}`)}</Note>}
        </div>
      ))}
    </fieldset>
  );
}

function Behind({ e, change, lists, at }: Work) {
  const guarantor = (n: number, next: Partial<Entry['guarantors'][number]>) => change({ guarantors: e.guarantors.map((g, i) => (i === n ? { ...g, ...next } : g)) });
  const thing = (n: number, next: Partial<Entry['security'][number]>) => change({ security: e.security.map((s, i) => (i === n ? { ...s, ...next } : s)) });
  return (
    <>
      <fieldset className="rows">
        <legend>Guarantors</legend>
        <p className="soft">A guarantor is a registered client, so the identity and the lists are checked already.</p>
        {e.guarantors.map((g, n) => (
          <div className="rows-one" role="group" aria-label={`Guarantor ${n + 1}`} key={n}>
            <Fields>
              <FindField label="Guarantor" required value={g.client} onChange={(client) => guarantor(n, { client })} find={findClients()} problem={at(`guarantors.${n}.client_id`)} />
              <Money label="Guarantees" required value={g.amount} onChange={(v) => guarantor(n, { amount: v })} problem={at(`guarantors.${n}.amount`)} />
              <Listed label="Relationship" required list={lists.guarantor} value={g.relationship} onChange={(v) => guarantor(n, { relationship: v })} problem={at(`guarantors.${n}.relationship`)} />
              <SelectField label="Answer of the guarantor" value={g.answer} onChange={(x) => guarantor(n, { answer: x.target.value as 'yes' })} options={Object.entries(answers).map(([value, [name]]) => ({ value, name }))} />
            </Fields>
            <div className="row"><Button aria-label={`Remove guarantor ${n + 1}`} onClick={() => change({ guarantors: e.guarantors.filter((_, i) => i !== n) })}>Remove</Button></div>
          </div>
        ))}
        <div className="row"><Button disabled={e.guarantors.length >= 20} onClick={() => change({ guarantors: [...e.guarantors, { amount: '', relationship: '', answer: 'waiting' }] })}>Add a guarantor</Button></div>
      </fieldset>
      <fieldset className="rows">
        <legend>Security</legend>
        <p className="soft">Things are added on the page of the client who owns them. Here somebody says how much of them is for this loan.</p>
        {e.security.map((s, n) => (
          <div className="rows-one" role="group" aria-label={`Security ${n + 1}`} key={n}>
            <Fields>
              <FindField label="Owner" required value={s.owner} onChange={(owner) => thing(n, { owner, item: '' })} find={findClients()} problem={at(`security.${n}.client_id`)} />
              {s.owner && <Things owner={s.owner.id} value={s.item} onChange={(item, free) => thing(n, { item, ...(s.amount ? {} : { amount: free }) })} problem={at(`security.${n}.item_id`)} />}
              <Money label="For this loan" required value={s.amount} onChange={(v) => thing(n, { amount: v })} problem={at(`security.${n}.amount`)} hint="Of what can be lent on it" />
            </Fields>
            <div className="row"><Button aria-label={`Remove security ${n + 1}`} onClick={() => change({ security: e.security.filter((_, i) => i !== n) })}>Remove</Button></div>
          </div>
        ))}
        <div className="row"><Button disabled={e.security.length >= 50} onClick={() => change({ security: [...e.security, { owner: e.kind === 'group' ? undefined : e.client, item: '', amount: '' }] })}>Add a security</Button></div>
      </fieldset>
    </>
  );
}

function Things({ owner, value, onChange, problem }: { owner: string; value: string; onChange: (item: string, lending: string) => void; problem?: string }) {
  const { data, problem: failed } = useLoad(`things ${owner}`, (signal) => core.GET('/clients/{id}/collateral', { params: { path: { id: owner } }, signal }));
  const here = (data?.items ?? []).filter((i) => i.status === 'here');
  return (
    <SelectField label="Thing" required value={value} onChange={(x) => onChange(x.target.value, here.find((i) => i.id === x.target.value)?.lending ?? '')} problem={problem ?? failed?.text}
      options={[{ value: '', name: data && !here.length ? 'This client has none' : 'Choose' }, ...here.map((i) => ({ value: i.id, name: `${i.name}, ${i.type.currency} ${amount(i.lending)} can be lent` }))]} />
  );
}

function More({ e, change, lists, at, id, saved }: Work & { id: string; saved: string[] }) {
  return (
    <>
      <Fields>
        <Listed label="Business sector" list={lists.business_line} value={e.sector} onChange={(sector) => change({ sector })} problem={at('sector')} />
        <TextField label="Employer or cooperative" maxLength={120} value={e.employer} onChange={(x) => change({ employer: x.target.value })} problem={at('employer')} hint="When it pays the loan from the pay" />
        <FilesField label="Papers of this application" value={e.files} onChange={(how) => change((now) => ({ files: how(now.files) }))} place={(f) => (saved.includes(f.id) ? { application: id } : 'own')} problem={at('files')} hint="Business licence, pay slips, report of the credit bureau" />
      </Fields>
      <TextArea label="Note" maxLength={1000} value={e.note} onChange={(x) => change({ note: x.target.value })} problem={at('note')} />
    </>
  );
}

function Review({ busy, result, problem, again, open }: { busy: boolean; result?: Schemas['LoanApplicationChecked']; problem?: Problem; again: () => void; open: (part: Part) => void }) {
  const place = problem?.field ? partOf(problem.field) : undefined;
  if (busy) return <span className="loading-line" />;
  if (!result) {
    return (
      <>
        {problem ? <Note tone="bad">{problem.text}</Note> : <Note>Something has changed. Check it again.</Note>}
        <div className="row">{place && place !== 'review' ? <Button onClick={() => open(place)}>Go to the field</Button> : <Button onClick={again}>Check again</Button>}</div>
      </>
    );
  }
  const stops = result.checks.filter((c) => c.result === 'stops').length;
  return (
    <div aria-live="polite" className="stack">
      <Figures items={[{ name: 'In all', value: amount(result.amount), note: result.currency }, { name: 'Loans', value: String(result.members.length) }, { name: 'Who decides', value: result.committee ? 'Credit committee' : 'One person' }, { name: 'Still in the way', value: String(stops) }]} />
      {stops > 0 && <Note tone="wait">It can be sent like this, but not approved before {stops === 1 ? 'this is' : 'these are'} solved.</Note>}
      <Checks of={result.checks} />
      <Loans of={result.members} currency={result.currency} />
      {result.members.length === 1 && <Schedule of={result.members[0]!.terms} />}
    </div>
  );
}

/** The products with their limits, for everybody who writes applications. */
export function WithProducts({ children }: { children: (all: Products) => React.ReactNode }) {
  const products = useLoad('loan products', (signal) => core.GET('/loan-calculator', { signal }));
  return <Loaded from={products}>{children}</Loaded>;
}

/** The kind and the names of everybody in an application. */
export async function namesIn(input: Schemas['LoanApplicationInput']) {
  const people = [...new Set([...input.members.map((m) => m.client_id), ...input.guarantors.map((g) => g.client_id), ...input.security.map((s) => s.client_id)])];
  const alone = input.members.length === 1 && input.members[0]!.client_id === input.client_id;
  const [all, group] = await Promise.all([clientsOf(people), alone ? [] : clientsOf([input.client_id], true)]);
  return { kind: (alone ? 'person' : 'group') as Kind, names: new Map([...all, ...group].map((c) => [c.id, c])) };
}
