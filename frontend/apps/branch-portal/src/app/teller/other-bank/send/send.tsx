'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Button, Card, CheckField, Details, Fields, Note, Pills, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money, typed } from '@binas/staff-web/amounts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { AliasField, aliasRight, useAlias } from '../../../../shared/counter/alias';
import { Waiting } from '../../../../shared/counter/after';
import { Room } from '../../../../shared/counter/client';
import { bankPaymentOf, bankPaymentPage, usePossible } from '../../../../shared/counter/data';
import { Serve, type Serving } from '../../../../shared/counter/serve';

const right = 'payments.payment.make';
type Input = Schemas['PartnerPaymentInput'];
type Quote = Schemas['PartnerQuote'];

export const Send = () => <Serve<Input> title="Send money to another bank" crumb={['To another bank', '/teller/other-bank']} right={right}>{(serving) => <Fill {...serving} />}</Serve>;

/** First the partner says who owns the number and what it costs. Only then can it be sent, and only as it was shown. */
function Fill({ of, sent, next }: Serving<Input>) {
  const { account } = of;
  const router = useRouter();
  const banks = useLoad('banks', (signal) => core.GET('/banks', { signal }));
  const { f, set } = useForm({ bank_id: '', number: '', amount: '', name: '', note: '' }, sent && right);
  const { sees } = useRights();
  const [way, setWay] = useState<'account' | 'alias'>(sent?.alias_id ? 'alias' : 'account');
  const alias = useAlias(account.currency);
  const who = way === 'alias' ? alias.found : undefined;
  const [asked, setAsked] = useState<{ key: string; quote?: Quote; problem?: Problem }>();
  const [asking, setAsking] = useState(false);
  const [seen, setSeen] = useState(false);
  const signed = useSigned(of, f.amount, { always: true, first: sent?.signed_by });
  const possible = usePossible(account.id, false, f.amount);
  const saving = useSaving();
  const what = { account_id: account.id, amount: typed(f.amount), ...(way === 'alias' ? { alias_id: who?.id } : { bank_id: f.bank_id, number: f.number.replace(/\s/g, '') }) };
  const key = JSON.stringify(what);
  const quote = asked?.key === key ? asked.quote : undefined;
  const problem = saving.problem ?? (asked?.key === key ? asked.problem : undefined);
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);
  const nobody = quote?.problem === 'not_found';
  async function ask() {
    const empty = (way === 'alias' ? ['alias_id', 'amount'] as const : ['bank_id', 'number', 'amount'] as const).find((name) => !(what as Partial<Record<string, string>>)[name]);
    if (empty) return setAsked({ key, problem: { ...problemOf({ code: 'field_missing' }), field: empty } });
    setAsking(true);
    let answer: { data?: Quote; error?: unknown };
    try { answer = await core.POST('/partner-payments/quotes', { body: what }); } catch { answer = { error: {} }; }
    setAsking(false);
    setSeen(false);
    setAsked({ key, quote: answer.data, problem: answer.data ? undefined : problemOf(answer.error) });
  }
  if (saving.sent) return <Waiting sent={saving.sent} way="none" back={saving.back} next={next} find={bankPaymentOf} page={bankPaymentPage} />;
  return (
    <Loaded from={banks}>{({ items }) => (
      <div className="home">
        <Form title="Who gets it" right={right} saving={saving} hideSend={!quote || nobody} fields={['alias_id', 'bank_id', 'number', 'amount', 'name', 'note', 'seen', 'signed_by']} onSave={async () => {
          if (!quote) return;
          const body: Input = { ...what, total: quote.cost.total, check_id: quote.check_id, name: quote.check_id || who ? undefined : f.name.trim() || undefined, note: f.note.trim() || undefined, seen, signed_by: signed.signed_by };
          let done: Schemas['PartnerPaymentMade'] | undefined;
          if (await saving.save(body, async (header) => { const got = await core.POST('/partner-payments', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(bankPaymentPage(done.id));
        }}>
          {sees(aliasRight) && <Pills label="Where it goes" value={way} onChange={setWay} options={[{ value: 'account', name: 'To an account or phone' }, { value: 'alias', name: 'To an alias' }]} />}
          <Fields>
            {way === 'alias' ? <AliasField of={alias} problem={at('alias_id')} /> : <>
            <SelectField label="Bank or wallet" required value={f.bank_id} onChange={(e) => set('bank_id', e.target.value)} problem={at('bank_id')} options={[{ value: '', name: 'Choose' }, ...items.filter((b) => b.active || b.id === f.bank_id).map((b) => ({ value: b.id, name: b.name }))]} />
            <TextField label="Account or phone there" required maxLength={60} autoComplete="off" value={f.number} onChange={(e) => set('number', e.target.value)} problem={at('number')} /></>}
            <TextField label={`Amount in ${account.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
            <TextField label="What for" maxLength={140} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
            {quote && !quote.check_id && !who && !nobody && <TextField label="Name of the receiver" required wide maxLength={100} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} hint="The bank did not tell us the name" />}
          </Fields>
          {who?.here ? <Note tone="wait">This is a client of ours. Use &quot;Transfer&quot; for it.</Note>
            : !quote && (way === 'account' || who) && <div className="row"><Button look="main" disabled={asking} onClick={ask}>{asking ? 'Asking' : who ? 'Ask for the fee' : 'Ask for the name and the fee'}</Button></div>}
          {asked?.key === key && asked.problem && !['alias_id', 'bank_id', 'number', 'amount'].includes(asked.problem.field ?? '') && <Note tone="bad">{asked.problem.text}</Note>}
          {quote && !nobody && (
            <>
              {signed.field}
              {at('signed_by') && <Note tone="bad">{at('signed_by')}</Note>}
              <CheckField label="The client said yes to the name and to the total. I compared the ID paper, the photo and the signature" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
              {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
            </>
          )}
        </Form>
        <div className="stack" aria-live="polite">
          {quote && (
            <Card title="Read this to the client">
              {nobody ? <Note tone="bad">No account there has this number. {quote.why}</Note>
                  : who ? <p className="figure"><strong>{who.name}</strong>, {who.bank?.name}</p>
                  : quote.name ? <p className="figure"><strong>{quote.name}</strong></p>
                  : <Note tone="wait">{quote.problem === 'no_answer' ? 'The bank did not tell us the name now.' : 'The bank does not tell us the name.'} Compare the number once more.</Note>}
              {!nobody && <Details items={[
                ['Arrives', money({ currency: quote.cost.currency, amount: quote.cost.arrives })], ['Fee', sum(quote.cost.currency, quote.cost.fee)], ['Tax', sum(quote.cost.currency, quote.cost.tax)],
                ['Leaves the account', <strong key="t" className="num">{sum(quote.cost.currency, quote.cost.total)}</strong>], ['Goes through', quote.partner],
              ]} />}
              {!nobody && !quote.same_day && <p className="soft">It is late today, so the banks settle it on the next day.</p>}
            </Card>
          )}
          <Room of={possible} currency={account.currency} />
        </div>
      </div>
    )}</Loaded>
  );
}
