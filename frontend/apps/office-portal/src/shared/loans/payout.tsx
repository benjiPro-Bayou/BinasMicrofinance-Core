'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, ButtonLink, Card, CheckField, Details, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { zero } from '@binas/staff-web/loans/parts';
import { placeOfLoan, read } from '@binas/staff-web/loans/words';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { home, homeLink } from './edit';

type Payout = Schemas['LoanPayout'];
type Member = Payout['members'][number];
type Entry = { client_id: string; loan_id: string; account_id: string; later: { on: string; amount: string }[]; automatic: boolean; chosen: boolean };
const right = 'loans.payout.make';

export function PayoutPage({ id }: { id: string }) {
  const one = useLoad(`payout ${id}`, (signal) => core.GET('/loan-applications/{id}/payout', { params: { path: { id } }, signal }));
  return (
    <Loaded from={one}>{(p) => (
      <>
        <PageHead title="Pay the loan out" crumb={<>{homeLink} / <Link href={`${home}/${id}`}>The application</Link></>} />
        {p.members.filter((m) => m.loan).map((m) => <Note key={m.client.id} tone="good">{m.client.name} has the loan <Link className="num" href={placeOfLoan(m.loan!.id)}>{m.loan!.name}</Link>.</Note>)}
        {p.problem ? <Note tone="bad">{read(p.problem)}{/[.?!]$/.test(p.problem) ? '' : '.'}</Note> : <PayoutForm key={p.version} id={id} p={p} done={one.again} />}
      </>
    )}</Loaded>
  );
}

function PayoutForm({ id, p, done }: { id: string; p: Payout; done: () => void }) {
  const router = useRouter();
  const open = p.members.filter((m) => !m.loan);
  const [entries, setEntries] = useState<Entry[]>(() => {
    const back = corrected(right)?.content as Partial<Schemas['LoanPayoutInput']> | undefined;
    return open.map((m) => {
      const sent = back?.members?.find((x) => x.client_id === m.client.id);
      return { client_id: m.client.id, loan_id: newId(), account_id: sent?.account_id ?? m.accounts[0]?.id ?? '', later: sent?.later ?? [], automatic: sent?.automatic ?? false, chosen: back ? !!sent : m.accounts.length > 0 };
    });
  });
  const [note, setNote] = useState(() => (corrected(right)?.content.note as string | undefined) ?? '');
  const saving = useSaving();
  const set = (n: number, change: Partial<Entry>) => setEntries((all) => all.map((e, i) => (i === n ? { ...e, ...change } : e)));
  const chosen = entries.filter((e) => e.chosen);
  if (!open.length) return null;
  return (
    <Form title={open.length > 1 ? 'Who gets the money now' : 'Into which account'} right={right} saving={saving} wrong={!chosen.length || chosen.some((e) => !e.account_id)} fields={['members.', 'note']} onSave={async () => {
      const body = { version: p.version, members: chosen.map(({ client_id, loan_id, account_id, later, automatic }) => ({ client_id, loan_id, account_id, automatic: automatic || undefined, later: later.map((x) => ({ on: x.on, amount: typed(x.amount) })) })), note: note.trim() || undefined };
      if (!await saving.save({ id, ...body }, (header) => core.POST('/loan-applications/{id}/payout', { params: { path: { id }, header }, body }))) return;
      if (open.length === 1) router.push(placeOfLoan(chosen[0]!.loan_id)); else done();
    }}>
      <Note>All checks run once more before the money goes out. Payments are due on the days that the client accepted.</Note>
      {open.map((m, n) => <One key={m.client.id} m={m} e={entries[n]!} p={p} alone={open.length === 1} set={(change) => set(n, change)} at={(name) => saving.at(`members.${chosen.indexOf(entries[n]!)}.${name}`)} />)}
      <TextField label="Note" maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} problem={saving.at('note')} />
    </Form>
  );
}

function One({ m, e, p, alone, set, at }: { m: Member; e: Entry; p: Payout; alone: boolean; set: (change: Partial<Entry>) => void; at: (name: string) => string | undefined }) {
  const part = (i: number, change: Partial<Entry['later'][number]>) => set({ later: e.later.map((x, k) => (k === i ? { ...x, ...change } : x)) });
  return (
    <Card title={m.client.name}>
      <Details items={[
        ['Client number', <span key="n" className="num">{m.number}</span>], ['Loan', `${p.currency} ${amount(m.amount)}`], ['The client gets', <strong key="g">{amount(m.gets)}</strong>],
        ...(zero(m.apart) ? [] : [['Then taken from the account for fees', amount(m.apart)] as [string, string]]), ...(m.first_on ? [['First payment', fullDay(m.first_on)] as [string, string]] : []),
      ]} />
      {!m.accounts.length ? <Note tone="wait">This client has no active savings account in {p.currency}. <ButtonLink href="/back-office/savings/new">Open one</ButtonLink></Note> : (
        <>
          {!alone && <CheckField label={`Pay ${m.client.name} now`} checked={e.chosen} onChange={(x) => set({ chosen: x.target.checked })} />}
          {e.chosen && (
            <>
              <Fields><SelectField label="Savings account" required value={e.account_id} onChange={(x) => set({ account_id: x.target.value })} problem={at('account_id')} options={m.accounts.map((a) => ({ value: a.id, name: `${a.number}, ${a.product}, ${a.owner}` }))} /></Fields>
              <CheckField label="The client agreed that each payment is taken from this account on its day" checked={e.automatic} onChange={(x) => set({ automatic: x.target.checked })} />
              {e.later.map((x, i) => (
                <Fields key={i}>
                  <TextField label={`Part ${i + 2} on`} type="date" required value={x.on} onChange={(v) => part(i, { on: v.target.value })} problem={at(`later.${i}.on`)} />
                  <TextField label={`Amount of part ${i + 2}`} required inputMode="decimal" autoComplete="off" value={x.amount} onChange={(v) => part(i, { amount: v.target.value })} problem={at(`later.${i}.amount`)} hint="Paid out after somebody looked" />
                </Fields>
              ))}
              {at('later') && <Note tone="bad">{at('later')}</Note>}
              {(e.later.length > 0 || p.parts_most > 1) && (
                <div className="row">
                  {e.later.length + 1 < p.parts_most && <Button type="button" onClick={() => set({ later: [...e.later, { on: '', amount: '' }] })}>{e.later.length ? 'One more part' : 'Pay it out in parts'}</Button>}
                  {e.later.length > 0 && <Button type="button" onClick={() => set({ later: e.later.slice(0, -1) })}>Remove the last part</Button>}
                </div>
              )}
            </>
          )}
        </>
      )}
    </Card>
  );
}
