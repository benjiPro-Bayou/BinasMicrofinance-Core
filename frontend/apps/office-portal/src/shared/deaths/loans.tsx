'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Note, Pills, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { placeOfLoan } from '@binas/staff-web/loans/words';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay } from '@binas/staff-web/parts';
import { payerChoices, payers, stateOfLoan, type Full, type Known, type Payer } from './words';

type OfLoan = Known & { x: Full['loans'][number] };
const decide = 'deaths.loan.decide', answer = 'deaths.claim.answer', family = 'deaths.family.pay';

export const Loans = ({ d, may, done }: Known & { may: boolean }) => (
  <>
    <p className="soft">Nothing is added to these loans any more. Anybody can pay them at the counter, also the family or a guarantor.</p>
    {d.loans.map((x) => <OneLoan key={x.loan.id} d={d} x={x} may={may} done={done} />)}
  </>
);

function OneLoan({ d, x, may, done }: OfLoan & { may: boolean }) {
  const { makes } = useRights();
  const { loan: l, claim } = x;
  const [state, tone] = stateOfLoan(x);
  const runs = l.status === 'active';
  const at = `/loans/${l.id}/`;
  const acts = !may ? [] : [
    ...(claim && makes(answer) && (runs || claim.state === 'paid') ? [{ name: claim.state === 'asked' ? 'Answer of the insurer' : 'Correct the answer of the insurer', right: answer, content: <Answer d={d} x={x} done={done} /> }] : []),
    ...(runs && makes(decide) ? [{ name: 'Who pays', right: decide, content: <Decide d={d} x={x} done={done} /> }] : []),
    ...(runs && makes(family) && ownSavings(d, l.currency).length ? [{ name: 'Pay with the savings', right: family, content: <Savings d={d} x={x} done={done} /> }] : []),
  ];
  const [what, setWhat] = useState(() => acts.find((a) => corrected(a.right, at))?.name ?? '');
  const act = acts.find((a) => a.name === what);
  return (
    <Card title={`Loan ${l.number}`} right={<Chip tone={tone}>{state}</Chip>}>
      <Details items={[
        ['Still owed', sum(l.currency, x.owed)], ['Nothing is added since', fullDay(x.stopped_on)], ['Loan', <Link key="loan" href={placeOfLoan(l.id)}>{l.product.name}, <span className="num">{l.number}</span></Link>], ['Paid by', x.payer ? payers[x.payer] : 'Not known yet'],
        ...(claim ? [['Insurer', claim.state === 'asked' ? `Asked on ${fullDay(claim.asked_on)}, no answer yet` : claim.state === 'paid' ? `Paid ${sum(l.currency, claim.paid ?? '0')} on ${fullDay(claim.answered_on!)}` : `Pays nothing, answer of ${fullDay(claim.answered_on!)}`] as [string, string]] : []),
        ...(claim?.note ? [['Note', claim.note] as [string, string]] : []),
        ...(x.guarantors.length ? [['Stand for the loan', x.guarantors.map((g, n) => <span key={g.id}>{n > 0 && ', '}<Link href={placeOfClient({ kind: 'person', id: g.id })}>{g.name}</Link></span>)] as [string, React.ReactNode]] : []),
      ]} />
      {acts.length > 0 && <Pills label={`What to do with the loan ${l.number}`} value={what} onChange={(name) => setWhat(name === what ? '' : name)} options={acts.map((a) => ({ value: a.name, name: a.name }))} />}
      {act && <div key={act.name}>{act.content}</div>}
    </Card>
  );
}

const pathOf = ({ d, x }: OfLoan) => ({ id: d.death.id, loan: x.loan.id });

function Decide(of: OfLoan) {
  const { d, x, done } = of;
  const path = pathOf(of), address = `/loans/${path.loan}/`;
  const { f, set } = useForm({ payer: '' as Payer | '', note: '' }, decide, address);
  const saving = useSaving(decide, address);
  return (
    <Form right={decide} saving={saving} fields={['payer', 'note']} onSave={async () => {
      if (!f.payer) return saving.miss('payer');
      const body = { version: d.version, payer: f.payer, note: f.note.trim() || undefined };
      if (await saving.save({ path, ...body }, (header) => core.POST('/deaths/{id}/loans/{loan}/payer', { params: { path, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Who pays" required value={f.payer} onChange={(e) => set('payer', e.target.value as Payer)} options={[{ value: '', name: 'Choose' }, ...payerChoices.filter((p) => p.value !== x.payer)]} problem={saving.at('payer')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      {f.payer === 'insurer' && <Note>The system writes down today as the day of the question. Send the papers to the insurer yourself.</Note>}
      {f.payer === 'savings' && <Note>The family gets nothing before this loan is paid.</Note>}
    </Form>
  );
}

function Answer(of: OfLoan) {
  const { d, x, done } = of;
  const path = pathOf(of), address = `/loans/${path.loan}/`;
  const { f, set } = useForm({ said: '' as '' | 'paid' | 'nothing', paid: '', note: '' }, answer, address);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(answer, address)?.files ?? []);
  const said = f.said || (f.paid ? 'paid' : '');
  const saving = useSaving(answer, address);
  return (
    <Form right={answer} saving={saving} fields={['said', 'paid', 'note', 'files']} onSave={async () => {
      if (!said) return saving.miss('said');
      if (said === 'paid' && !f.paid.trim()) return saving.miss('paid');
      const body = { version: d.version, paid: said === 'paid' ? typed(f.paid) : undefined, note: f.note.trim() || undefined, files: files.map((y) => y.id) };
      if (await saving.save({ path, ...body }, (header) => core.POST('/deaths/{id}/loans/{loan}/claim', { params: { path, header }, body }))) done();
    }}>
      {x.claim?.state !== 'asked' && <Note tone="wait">The new answer takes the place of the one before.</Note>}
      <Fields>
        <SelectField label="What the insurer said" required value={said} onChange={(e) => set('said', e.target.value as typeof f.said)} options={[{ value: '', name: 'Choose' }, { value: 'paid', name: 'It paid' }, { value: 'nothing', name: 'It pays nothing' }]} problem={saving.at('said')} />
        {said === 'paid' && <TextField label={`Money that came to the bank, ${x.loan.currency}`} required inputMode="decimal" value={f.paid} onChange={(e) => set('paid', e.target.value)} problem={saving.at('paid')} hint={`At most ${sum(x.loan.currency, x.owed)}${x.claim?.state === 'paid' ? ' and what was written down before' : ''}`} />}
        <FilesField label="Letter of the insurer" value={files} onChange={setFiles} problem={saving.within('files')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      {said === 'nothing' && <Note>Somebody else must pay then: say who, under Who pays.</Note>}
    </Form>
  );
}

/** Savings that only the client owned. */
const ownSavings = (d: Full, currency: string): Schemas['Account'][] => d.accounts.filter((a) => a.account.kind === 'savings' && a.account.currency === currency && a.owners.length === 0).map((a) => a.account);

function Savings(of: OfLoan) {
  const { d, x, done } = of;
  const path = pathOf(of), address = `/loans/${path.loan}/`;
  const { currency } = x.loan;
  const own = ownSavings(d, currency);
  const { f, set } = useForm({ account_id: own[0]!.id, amount: '' }, family, address);
  const saving = useSaving(family, address);
  return (
    <Form right={family} saving={saving} fields={['account_id', 'amount']} onSave={async () => {
      if (!f.amount.trim()) return saving.miss('amount');
      const body = { version: d.version, account_id: f.account_id, amount: typed(f.amount) };
      if (await saving.save({ path, ...body }, (header) => core.POST('/deaths/{id}/loans/{loan}/savings', { params: { path, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="From the account" required value={f.account_id} onChange={(e) => set('account_id', e.target.value)} options={own.map((a) => ({ value: a.id, name: `${a.number}, ${sum(currency, a.balance)}` }))} problem={saving.at('account_id')} />
        <TextField label={`Amount, ${currency}`} required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`${sum(currency, x.owed)} is still owed`} />
      </Fields>
    </Form>
  );
}
