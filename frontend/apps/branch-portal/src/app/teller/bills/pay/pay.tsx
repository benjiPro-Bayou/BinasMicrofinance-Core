'use client';

import Link from 'next/link';
import { useEffect, useState, type ReactNode } from 'react';
import { useRouter } from 'next/navigation';
import { Button, Card, CheckField, Details, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, money, typed } from '@binas/staff-web/amounts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { doneNow, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { filled, FormFields, questionOf, textOf, type FormValues } from '@binas/staff-web/menus/form-fields';
import { Form, fullDay, fullTime, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { useMyDrawer } from '../../../../shared/cash/data';
import { WithDrawer } from '../../../../shared/cash/drawer';
import { Waiting } from '../../../../shared/counter/after';
import { Room } from '../../../../shared/counter/client';
import { bankPaymentOf, billPage, usePossible } from '../../../../shared/counter/data';
import { Serve, type Serving } from '../../../../shared/counter/serve';

const right = 'payments.payment.make';
type Input = Schemas['BillInput'];
type Found = Schemas['BillFound'];
type Biller = Schemas['Biller'];

/** With a form, only the biller of that form is there. */
export const Pay = ({ form }: { form?: string }) => <Serve<Input> title="Pay a bill" crumb={['Bills', '/teller/bills']} right={right}>{(serving) => <FromAccount {...serving} only={form} />}</Serve>;

/** Somebody without an account pays in cash, with a name and a phone. */
export function PayInCash() {
  const mine = useMyDrawer();
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title="Pay a bill in cash" crumb={<Link href="/teller/bills">Bills</Link>} />
      <WithDrawer from={mine}>{() => <Fill key={round} sent={corrected(right, '/bills/payments')?.content as Input | undefined} next={() => setRound((n) => n + 1)} />}</WithDrawer>
    </>
  );
}

const payer = (sent?: Input) => ({ name: sent?.visitor?.name ?? '', phone: sent?.visitor?.phone ?? '' });
const rules: Record<Biller['amount'], string> = { exact: 'This biller takes only the whole bill', part: 'The whole bill or a part of it', more: 'The whole bill or more', any: 'The payer chooses' };
const none = { not_found: 'The biller does not know this number.', no_answer: 'The biller did not answer. Nothing was taken. Try again in a minute.', nothing: 'There is nothing to pay for this number.' };

/** First the bill and the total, then the yes of the payer. Only the bill that was shown can be paid, and only for that sum. */
function FromAccount({ of, sent, next, only }: Serving<Input> & { only?: string }) {
  const { account } = of;
  const [amount, setAmount] = useState('');
  const signed = useSigned(of, amount, { always: true, first: sent?.signed_by });
  const possible = usePossible(account.id, false, amount);
  return <Fill sent={sent} next={next} only={only} account={account} onAmount={setAmount} signed={signed} side={<Room of={possible} currency={account.currency} />} />;
}

function Fill({ account, sent, next, only, onAmount, signed, side }: {
  /** Without one a visitor pays in cash. */
  account?: { id: string; currency: string }; sent?: Input; next: () => void; only?: string; onAmount?: (amount: string) => void; signed?: ReturnType<typeof useSigned>; side?: ReactNode;
}) {
  const router = useRouter();
  const billers = useLoad('billers', (signal) => core.GET('/billers', { signal }));
  const { f, set } = useForm({ partner_id: '', number: '', amount: '', note: '', form_id: '', values: {} as FormValues, ...payer(sent) }, sent && right);
  const [asked, setAsked] = useState<{ bill: string; amount: string; found?: Found; problem?: Problem }>();
  const [asking, setAsking] = useState(false);
  const [seen, setSeen] = useState(false);
  const list = (billers.data?.items ?? []).filter((b) => !only || b.forms.some((x) => x.id === only));
  const biller = only ? list[0] : list.find((b) => b.id === f.partner_id);
  const form = biller?.forms.find((x) => x.id === (only ?? f.form_id)) ?? biller?.forms[0];
  const values = form && filled(form.fields, f.values);
  const numberField = form?.fields.find((x) => x.use === 'number');
  const number = (numberField ? f.values[numberField.key] ?? '' : f.number).replace(/\s/g, '');
  const amount = typed(f.amount);
  // What belongs to the amount is not in here: another amount is no other bill.
  const which = { partner_id: biller?.id ?? '', number, form_id: form?.id, values: values && Object.fromEntries(Object.entries(values).filter(([k]) => form.fields.find((x) => x.key === k)?.use !== 'amount')) };
  const bill = JSON.stringify(which);
  const same = asked?.bill === bill;
  const found = same ? asked.found : undefined;
  const ready = found?.cost && asked?.amount === amount ? found : undefined;
  const taken = found?.cost?.amount ?? f.amount;
  useEffect(() => onAmount?.(taken), [onAmount, taken]);
  const currency = account?.currency ?? biller?.currency ?? '';
  const saving = useSaving();
  const problem = saving.problem ?? (same && asked?.amount === amount ? asked.problem : undefined);
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);
  const say = (text: string) => sum(currency, text);
  async function ask() {
    const empty = !biller ? 'partner_id' : !number ? (numberField ? `values.${numberField.key}` : 'number') : biller.arrives === 'none' && !amount ? 'amount' : undefined;
    if (empty) return setAsked({ bill, amount, problem: { ...problemOf({ code: 'field_missing' }), field: empty } });
    setAsking(true);
    let answer: { data?: Found; error?: unknown };
    // A bill that was found already is not asked for again, only what another amount costs.
    try { answer = await core.POST('/bills/questions', { body: { ...which, account_id: account?.id, amount: amount || undefined, check_id: found?.check_id } }); } catch { answer = { error: {} }; }
    setAsking(false);
    setSeen(false);
    const whole = !amount && answer.data?.cost?.amount;
    if (whole) set('amount', whole);
    setAsked({ bill, amount: whole || amount, found: answer.data ?? found, problem: answer.data ? undefined : problemOf(answer.error) });
  }
  if (saving.sent) return <Waiting sent={saving.sent} way={account ? 'none' : 'in'} back={saving.back} next={next} find={bankPaymentOf} page={billPage} />;
  return (
    <Loaded from={billers}>{() => {
      const change = (name: 'partner_id' | 'number' | 'form_id', value: string) => { set(name, value); set('amount', ''); };
      const amountField = form?.fields.find((x) => x.use === 'amount');
      return (
        <div className="home">
          <Form title="Which bill" right={right} saving={saving} hideSend={!ready} fields={['partner_id', 'number', 'amount', 'note', 'seen', 'signed_by', 'visitor.name', 'visitor.phone', 'values.']} onSave={async () => {
            if (!ready?.cost) return;
            if (!account && !f.name.trim()) return saving.miss('visitor.name');
            if (!account && !f.phone.trim()) return saving.miss('visitor.phone');
            const body: Input = { ...which, ...(account ? { account_id: account.id } : { visitor: { name: f.name, phone: f.phone } }), check_id: ready.check_id, amount: ready.cost.amount, total: ready.cost.total, note: f.note.trim() || undefined, seen, signed_by: signed?.signed_by };
            let done: Schemas['PartnerPaymentMade'] | undefined;
            if (await saving.save(body, async (header) => { const got = await core.POST('/bills/payments', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(billPage(done.id));
          }}>
            {list.length === 0 && <Note tone="wait">{only ? 'This biller takes no money at the counter now.' : 'No biller takes money at the counter now.'}</Note>}
            <Fields>
              <SelectField label="Biller" required disabled={!!only} value={biller?.id ?? ''} onChange={(e) => change('partner_id', e.target.value)} problem={at('partner_id')} options={[{ value: '', name: 'Choose' }, ...list.map((b) => ({ value: b.id, name: b.name }))]} />
              {!only && (biller?.forms.length ?? 0) > 1 && <SelectField label="What for" value={form!.id} onChange={(e) => change('form_id', e.target.value)} options={biller!.forms.map((x) => ({ value: x.id, name: textOf(x.titles) }))} />}
              {form ? <FormFields fields={form.fields} values={f.values} set={(key, v) => { set('values', { ...f.values, [key]: v }); set('amount', ''); }} problem={at} skipAmount />
                : <TextField label={biller?.number_name ?? 'Customer number'} required maxLength={60} autoComplete="off" value={f.number} onChange={(e) => change('number', e.target.value)} problem={at('number')} />}
              {(biller?.arrives === 'none' || found && biller?.amount !== 'exact') && <TextField label={`${amountField ? textOf(amountField.labels) : 'Amount'} in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint={biller && rules[biller.amount]} />}
              <TextField label="Note" maxLength={140} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
            </Fields>
            {!ready && <div className="row"><Button look="main" disabled={asking} onClick={ask}>{asking ? 'Asking' : found ? 'Ask for the total' : 'Look for the bill'}</Button></div>}
            {problem && !saving.problem && !['partner_id', 'number'].includes(problem.field ?? '') && !problem.field?.startsWith('values.') && !(problem.field === 'amount' && (found || biller?.arrives === 'none')) && <Note tone="bad">{problem.text}</Note>}
            {ready && (
              <>
                {signed?.field}
                {!account && (
                  <Fields>
                    <TextField label="Name of the payer" required maxLength={200} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('visitor.name')} hint="At least two names, as on the ID" />
                    <TextField label="Mobile phone of the payer" required inputMode="tel" maxLength={30} autoComplete="off" value={f.phone} onChange={(e) => set('phone', e.target.value)} problem={at('visitor.phone')} hint="The final answer goes there by SMS" />
                  </Fields>
                )}
                {at('signed_by') && <Note tone="bad">{at('signed_by')}</Note>}
                <CheckField label={account ? 'The client said yes to the bill and to the total. I compared the ID paper, the photo and the signature' : 'The payer said yes to the bill and to the total. I counted the cash'} checked={seen} onChange={(e) => setSeen(e.target.checked)} />
                {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
              </>
            )}
          </Form>
          <div className="stack" aria-live="polite">
            {found && (
              <Card title={account ? 'Read this to the client' : 'Read this to the payer'}>
                {found.problem ? <Note tone="bad">{none[found.problem]} {found.why}</Note> : (
                  <>
                    {found.name && <p className="figure"><strong>{found.name}</strong></p>}
                    {found.late && <Note tone="wait">This bill is late.</Note>}
                    {found.paid_before && <Note tone="wait">The same amount was paid for this number on {fullTime(found.paid_before)}. Ask the client whether to pay again.</Note>}
                    {form && ready?.cost && <p><strong>{questionOf(form, f.values, say(ready.cost.amount))}</strong></p>}
                    <Details items={[
                      ...(found.period ? [['For', found.period] as [string, string]] : []), ...(found.reference ? [['Bill', found.reference] as [string, string]] : []), ...(found.due_on ? [['Due', fullDay(found.due_on)] as [string, string]] : []),
                      ...(found.amount ? [['Amount of the bill', say(found.amount)] as [string, string]] : []), ...(found.late_charge && !isNothing(found.late_charge) ? [['Charge for a late bill', say(found.late_charge)] as [string, string]] : []),
                      ...(found.paid && !isNothing(found.paid) ? [['Paid of it before', say(found.paid)] as [string, string], ['Still to pay', say(found.left!)] as [string, string]] : []),
                      ...(ready?.cost ? [['Goes to the biller', money({ currency: ready.cost.currency, amount: ready.cost.arrives })] as [string, string], ['Fee', say(ready.cost.fee)] as [string, string], ['Tax', say(ready.cost.tax)] as [string, string], [account ? 'Leaves the account' : 'Cash to take', <strong key="t" className="num">{say(ready.cost.total)}</strong>] as [string, ReactNode]] : []),
                    ]} />
                    {found.others > 0 && <p className="soft">There {found.others === 1 ? 'is 1 more open bill' : `are ${found.others} more open bills`} for this number. This is the oldest one.</p>}
                  </>
                )}
              </Card>
            )}
            {side}
          </div>
        </div>
      );
    }}</Loaded>
  );
}
