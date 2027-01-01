'use client';

import { useState, type ReactNode } from 'react';
import { useRouter } from 'next/navigation';
import { Button, Card, CheckField, Details, Fields, Note, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, money, typed } from '@binas/staff-web/amounts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, fullTime, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { Waiting } from '../../../../shared/counter/after';
import { Room } from '../../../../shared/counter/client';
import { bankPaymentOf, billPage, usePossible } from '../../../../shared/counter/data';
import { Serve, type Serving } from '../../../../shared/counter/serve';

const right = 'payments.payment.make';
type Input = Schemas['BillInput'];
type Found = Schemas['BillFound'];
type Biller = Schemas['Biller'];

export const Pay = () => <Serve<Input> title="Pay a bill" crumb={['Bills', '/teller/bills']} right={right}>{(serving) => <Fill {...serving} />}</Serve>;

const rules: Record<Biller['amount'], string> = { exact: 'This biller takes only the whole bill', part: 'The whole bill or a part of it', more: 'The whole bill or more', any: 'The payer chooses' };
const none = { not_found: 'The biller does not know this number.', no_answer: 'The biller did not answer. Nothing was taken. Try again in a minute.', nothing: 'There is nothing to pay for this number.' };

/** First the bill and the total, then the yes of the payer. Only the bill that was shown can be paid, and only for that sum. */
function Fill({ of, sent, next }: Serving<Input>) {
  const { account } = of;
  const router = useRouter();
  const billers = useLoad('billers', (signal) => core.GET('/billers', { signal }));
  const { f, set } = useForm({ partner_id: '', number: '', amount: '', note: '' }, sent && right);
  const [asked, setAsked] = useState<{ bill: string; amount: string; found?: Found; problem?: Problem }>();
  const [asking, setAsking] = useState(false);
  const [seen, setSeen] = useState(false);
  const number = f.number.replace(/\s/g, '');
  const amount = typed(f.amount);
  const bill = `${f.partner_id} ${number}`;
  const same = asked?.bill === bill;
  const found = same ? asked.found : undefined;
  const ready = found?.cost && asked?.amount === amount ? found : undefined;
  const signed = useSigned(of, found?.cost?.amount ?? f.amount, { always: true, first: sent?.signed_by });
  const possible = usePossible(account.id, false, found?.cost?.amount ?? f.amount);
  const saving = useSaving();
  const problem = saving.problem ?? (same && asked?.amount === amount ? asked.problem : undefined);
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);
  const say = (text: string) => sum(account.currency, text);
  async function ask(biller?: Biller) {
    const empty = !f.partner_id ? 'partner_id' : !number ? 'number' : biller?.arrives === 'none' && !amount ? 'amount' : undefined;
    if (empty) return setAsked({ bill, amount, problem: { ...problemOf({ code: 'field_missing' }), field: empty } });
    setAsking(true);
    let answer: { data?: Found; error?: unknown };
    // A bill that was found already is not asked for again, only what another amount costs.
    try { answer = await core.POST('/bills/questions', { body: { partner_id: f.partner_id, account_id: account.id, number, amount: amount || undefined, check_id: found?.check_id } }); } catch { answer = { error: {} }; }
    setAsking(false);
    setSeen(false);
    const whole = !amount && answer.data?.cost?.amount;
    if (whole) set('amount', whole);
    setAsked({ bill, amount: whole || amount, found: answer.data ?? found, problem: answer.data ? undefined : problemOf(answer.error) });
  }
  if (saving.sent) return <Waiting sent={saving.sent} way="none" back={saving.back} next={next} find={bankPaymentOf} page={billPage} />;
  return (
    <Loaded from={billers}>{({ items }) => {
      const biller = items.find((b) => b.id === f.partner_id);
      const change = (name: 'partner_id' | 'number', value: string) => { set(name, value); set('amount', ''); };
      return (
        <div className="home">
          <Form title="Which bill" right={right} saving={saving} hideSend={!ready} fields={['partner_id', 'number', 'amount', 'note', 'seen', 'signed_by']} onSave={async () => {
            if (!ready?.cost) return;
            const body: Input = { partner_id: f.partner_id, account_id: account.id, number, check_id: ready.check_id, amount: ready.cost.amount, total: ready.cost.total, note: f.note.trim() || undefined, seen, signed_by: signed.signed_by };
            let done: Schemas['PartnerPaymentMade'] | undefined;
            if (await saving.save(body, async (header) => { const got = await core.POST('/bills/payments', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(billPage(done.id));
          }}>
            {items.length === 0 && <Note tone="wait">No biller takes money at the counter now.</Note>}
            <Fields>
              <SelectField label="Biller" required value={f.partner_id} onChange={(e) => change('partner_id', e.target.value)} problem={at('partner_id')} options={[{ value: '', name: 'Choose' }, ...items.map((b) => ({ value: b.id, name: b.name }))]} />
              <TextField label={biller?.number_name ?? 'Customer number'} required maxLength={60} autoComplete="off" value={f.number} onChange={(e) => change('number', e.target.value)} problem={at('number')} />
              {(biller?.arrives === 'none' || found && biller?.amount !== 'exact') && <TextField label={`Amount in ${account.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint={biller && rules[biller.amount]} />}
              <TextField label="Note" maxLength={140} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
            </Fields>
            {!ready && <div className="row"><Button look="main" disabled={asking} onClick={() => ask(biller)}>{asking ? 'Asking' : found ? 'Ask for the total' : 'Look for the bill'}</Button></div>}
            {problem && !saving.problem && !['partner_id', 'number'].includes(problem.field ?? '') && !(problem.field === 'amount' && (found || biller?.arrives === 'none')) && <Note tone="bad">{problem.text}</Note>}
            {ready && (
              <>
                {signed.field}
                {at('signed_by') && <Note tone="bad">{at('signed_by')}</Note>}
                <CheckField label="The client said yes to the bill and to the total. I compared the ID paper, the photo and the signature" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
                {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
              </>
            )}
          </Form>
          <div className="stack" aria-live="polite">
            {found && (
              <Card title="Read this to the client">
                {found.problem ? <Note tone="bad">{none[found.problem]} {found.why}</Note> : (
                  <>
                    {found.name && <p className="figure"><strong>{found.name}</strong></p>}
                    {found.late && <Note tone="wait">This bill is late.</Note>}
                    {found.paid_before && <Note tone="wait">The same amount was paid for this number on {fullTime(found.paid_before)}. Ask the client whether to pay again.</Note>}
                    <Details items={[
                      ...(found.period ? [['For', found.period] as [string, string]] : []), ...(found.reference ? [['Bill', found.reference] as [string, string]] : []), ...(found.due_on ? [['Due', fullDay(found.due_on)] as [string, string]] : []),
                      ...(found.amount ? [['Amount of the bill', say(found.amount)] as [string, string]] : []), ...(found.late_charge && !isNothing(found.late_charge) ? [['Charge for a late bill', say(found.late_charge)] as [string, string]] : []),
                      ...(found.paid && !isNothing(found.paid) ? [['Paid of it before', say(found.paid)] as [string, string], ['Still to pay', say(found.left!)] as [string, string]] : []),
                      ...(ready?.cost ? [['Goes to the biller', money({ currency: ready.cost.currency, amount: ready.cost.arrives })] as [string, string], ['Fee', say(ready.cost.fee)] as [string, string], ['Tax', say(ready.cost.tax)] as [string, string], ['Leaves the account', <strong key="t" className="num">{say(ready.cost.total)}</strong>] as [string, ReactNode]] : []),
                    ]} />
                    {found.others > 0 && <p className="soft">There {found.others === 1 ? 'is 1 more open bill' : `are ${found.others} more open bills`} for this number. This is the oldest one.</p>}
                  </>
                )}
              </Card>
            )}
            <Room of={possible} currency={account.currency} />
          </div>
        </div>
      );
    }}</Loaded>
  );
}
