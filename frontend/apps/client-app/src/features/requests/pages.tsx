import React, { useState } from 'react';
import { View } from 'react-native';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Big, Button, Buttons, Card, Check, Facts, Field, FormCard, Group, H, Note, P, Panel, Row, Screen, StepPills, Txt, buzz, color } from '@binas/ui-mobile';
import { newId } from '../../data/id';
import { useMine } from '../../data/mine';
import type { Guarantee, Input, LoanCost, MyData, Product, Request } from '../../data/server';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { Go, failed, loaded } from '../loaded';
import { amountText, dayText, isZero, momentText, plainAmount, useWork, why } from '../say';
import { PinPage } from '../signin/pages';
import { fields, kindIcon, kindName, oftenText, requestGoesOn, requestState, requestTitle, timeText } from '../words';

const useRequests = () => useMine<{ items: Request[] }>('/requests');

/** What a client can ask for. */
export function Apply() {
  const go = useGo();
  const products = useMine<{ items: Product[] }>('/products');
  const row = (p: Product) => <Row key={p.id} icon={kindIcon[p.kind]} title={p.name} sub={p.description ?? [p.rate ? t('{rate}% a year', { rate: p.rate }) : '', p.currency].filter(Boolean).join(', ')} onPress={() => go.to('ProductPage', { of: p })} />;
  return (
    <Screen tabs title={t('Apply')}>
      <Group><Row icon="clipboard-check" title={t('My requests')} sub={t('See how far they are')} onPress={() => go.to('Requests')} /></Group>
      {loaded(products, ({ items }) => {
        const groups: [string, Product[]][] = [[t('Loans'), items.filter((p) => p.kind === 'loan')], [t('Savings'), items.filter((p) => p.kind === 'savings')], [t('Deposits'), items.filter((p) => p.kind === 'fixed_deposit' || p.kind === 'recurring_deposit')], [t('Shares'), items.filter((p) => p.kind === 'share')]];
        return items.length ? <>{groups.filter(([, list]) => list.length).map(([name, list]) => <View key={name} style={{ gap: 14 }}><H>{name}</H><Group>{list.map(row)}</Group></View>)}</> : <P>{t('There is nothing that you can ask for in the app now. Please ask your branch.')}</P>;
      })}
      <P>{t('A person at your branch looks at each request. You get a message with the answer.')}</P>
    </Screen>
  );
}

/** One product, with what it costs, and the request for it. A loan shows its whole cost before anybody can ask for it. */
export function ProductPage() {
  const go = useGo();
  const { of: p, instead } = useParams('ProductPage');
  const old = instead?.details;
  const loan = p.kind === 'loan';
  const share = p.kind === 'share';
  const [id] = useState(newId);
  const [step, setStep] = useState(0);
  const typed = (amount?: string) => (amount ? typedMoney(amount) : '');
  const [amount, setAmount] = useState(typed(old?.amount ?? p.usual));
  const [count, setCount] = useState(String((share ? old?.shares : old?.count) ?? p.count_usual ?? ''));
  const [purpose, setPurpose] = useState(old?.purpose ?? '');
  const [income, setIncome] = useState(typed(old?.income));
  const [expenses, setExpenses] = useState(typed(old?.expenses));
  const [note, setNote] = useState(old?.note ?? '');
  const [bureau, setBureau] = useState(false);
  const [cost, setCost] = useState<LoanCost>();
  const allowed = useMine<MyData>(loan ? '/my-data' : null);
  const w = useWork();
  const n = Number(count) || undefined;
  const withAmount = loan || p.kind === 'fixed_deposit' || p.kind === 'recurring_deposit';
  const withTime = withAmount && p.count_usual !== undefined;
  const limits = p.least && p.most ? t('{least} to {most}', { least: amountText(p.least), most: amountText(p.most) }) : p.least ? t('{least} or more', { least: amountText(p.least) }) : undefined;
  const times = p.count_least !== undefined && p.count_most !== undefined ? (p.count_least === p.count_most ? String(p.count_least) : t('{least} to {most}', { least: p.count_least, most: p.count_most })) : undefined;
  const digits = (text: string) => text.replace(/\D/g, '').slice(0, 4);
  const text = (x: string) => x.trim() || undefined;
  const money = (x: string) => (x ? plainAmount(x) : undefined);
  const ready = share ? !!n : !withAmount || (!!money(amount) && !isZero(money(amount)!));
  const asks = bureau || !!allowed.data?.permissions.find((x) => x.what === 'bureau')?.given;
  const count2 = () => w.run(async () => { setCost(await mine<LoanCost>('POST', '/loan-cost', { product_id: p.id, amount: money(amount)!, count: n } satisfies Input['cost'])); setStep(1); });
  const send = () => w.run(async () => {
    if (loan && bureau) await mine('PUT', '/my-data/permissions', { what: 'bureau', given: true });
    await mine('POST', '/requests', { id, what: p.kind, product_id: p.id, details: { amount: withAmount ? money(amount) : undefined, count: withTime || loan ? n : undefined, shares: share ? n : undefined, purpose: loan ? text(purpose) : undefined, income: loan ? money(income) : undefined, expenses: loan ? money(expenses) : undefined, note: text(note) } } satisfies Input['request']);
    // The new one is there first, so nothing is lost when the old one cannot be taken back any more.
    if (instead) await mine('POST', `/requests/${instead.id}/withdraw`).catch((e) => showBanner(t('The old request is still there.'), why(e), 'alert-triangle'));
    buzz('success');
    go.swap('RequestPage', { id });
  });
  const back = step ? () => setStep(step - 1) : go.back;
  return (
    <Screen title={p.name} onBack={back}>
      {loan ? <StepPills names={[t('Loan'), t('Cost'), t('About you')]} at={step} /> : null}
      <Panel id={String(step)}>
        {step === 0 ? (
          <>
            {p.description ? <P>{p.description}</P> : null}
            <Facts rows={[
              [t('Type'), kindName(p.kind)], ...(p.rate ? [[t('Interest'), t('{rate}% a year', { rate: p.rate })] as [string, string]] : []), ...(p.price ? [[t('Price of one'), `${p.currency} ${amountText(p.price)}`] as [string, string]] : []),
              ...(p.unit && (loan || p.kind === 'recurring_deposit') ? [[t('You pay'), oftenText(p.every, p.unit)] as [string, string]] : []),
            ]} />
            <FormCard>
              {withAmount ? <Field need label={p.kind === 'recurring_deposit' ? t('Amount each time, {currency}', { currency: p.currency }) : t('Amount, {currency}', { currency: p.currency })} value={amount} onChange={(x) => setAmount(typedMoney(x))} keys="decimal-pad" hint={limits} /> : null}
              {withTime ? <Field need label={loan ? t('Number of payments') : t('Time, in {unit}', { unit: { days: t('days'), weeks: t('weeks'), months: t('months'), years: t('years') }[p.unit ?? 'months'] })} value={count} onChange={(x) => setCount(digits(x))} keys="number-pad" hint={times} /> : null}
              {share ? <Field need label={t('Number of shares')} value={count} onChange={(x) => setCount(digits(x))} keys="number-pad" hint={times} /> : null}
              {loan ? <Field label={t('What is it for?')} value={purpose} onChange={setPurpose} max={60} caps="words" /> : <Field label={t('Note for the branch')} value={note} onChange={setNote} lines={3} max={500} />}
            </FormCard>
            {failed(w.error)}
            {loan ? <Go label={t('See the cost')} busy={w.busy} off={!ready} onPress={count2} /> : <Go label={t('Send the request')} busy={w.busy} off={!ready} onPress={send} />}
          </>
        ) : null}
        {step === 1 && cost ? <Cost of={cost} p={p} next={() => setStep(2)} back={back} /> : null}
        {step === 2 ? (
          <>
            <FormCard>
              <Field label={t('Your income in a month')} value={income} onChange={(x) => setIncome(typedMoney(x))} keys="decimal-pad" />
              <Field label={t('Your expenses in a month')} value={expenses} onChange={(x) => setExpenses(typedMoney(x))} keys="decimal-pad" />
              <Field label={t('Note for the branch')} value={note} onChange={setNote} lines={3} max={500} hint={t('For example who can guarantee for you')} />
            </FormCard>
            <Card pad={8} style={{ paddingHorizontal: 18 }}><Check label={t('You may ask the credit bureau about my other loans')} value={asks} onChange={setBureau} /></Card>
            <P>{t('This is a question and not a contract. Before you get the money, you sign the facts of the loan at your branch.')}</P>
            {failed(w.error)}
            <Buttons><Go label={t('Send the request')} busy={w.busy} onPress={send} /><Button kind="plain" label={t('Back')} onPress={back} /></Buttons>
          </>
        ) : null}
      </Panel>
    </Screen>
  );
}

function Cost({ of: c, p, next, back }: { of: LoanCost; p: Product; next: () => void; back: () => void }) {
  const [all, setAll] = useState(false);
  const money = (x: string) => `${c.currency} ${amountText(x)}`;
  const first = c.plan[0];
  const same = c.plan.slice(0, -1).every((r) => r.total === first?.total);
  return (
    <>
      <Card>
        {first ? <Big value={money(first.total)}><Txt size={14.5} c={color.sub} center>{same ? oftenText(p.every, p.unit) : t('the first payment')}</Txt></Big> : null}
        <Facts bare rows={[
          [t('You get'), money(c.payout)], ...(isZero(c.apart) ? [] : [[t('You pay at the start'), money(c.apart)] as [string, string]]), [t('Number of payments'), String(c.plan.length)], [t('Interest in all'), money(c.interest)], [t('Fees and taxes in all'), money(c.fees)],
          [t('The loan costs you'), money(c.cost)], [t('Interest in a year'), `${c.rate}%`], [t('Whole cost in a year'), `${c.true_rate}%`],
        ]} total={[t('You pay back in all'), money(c.repaid)]} />
      </Card>
      {c.start_fees.length ? <><H>{t('Fees at the start')}</H><Facts rows={c.start_fees.map((f) => [f.name, money(f.amount)])} /></> : null}
      {c.later.length ? <Note>{t('More can come later: {what}.', { what: c.later.join(', ') })}</Note> : null}
      {all ? <Group>{c.plan.map((r) => <Row key={r.number} letters={String(r.number)} title={dayText(r.due_on)} sub={t('Loan {amount}', { amount: amountText(r.principal) })} value={amountText(r.total)} />)}</Group> : <Button kind="plain" icon="calendar" label={t('See every payment')} onPress={() => setAll(true)} />}
      <P>{t('This is how it is when the loan is paid out today. Your branch tells you the final numbers.')}</P>
      <Buttons><Button label={t('Go on')} onPress={next} /><Button kind="plain" label={t('Change the amount')} onPress={back} /></Buttons>
    </>
  );
}

export function Requests() {
  const go = useGo();
  const list = useRequests();
  return (
    <Screen title={t('My requests')} onBack={go.back}>
      {loaded(list, ({ items }) => (items.length ? <Group>{items.map((r) => <Row key={r.id} icon={r.what === 'data' ? 'pencil' : kindIcon[r.what]} title={requestTitle(r)} sub={`${r.number}, ${dayText(r.asked_at)}`} chip={requestState(r)} right={null} onPress={() => go.to('RequestPage', { id: r.id })} />)}</Group> : <P center>{t('You have asked for nothing yet.')}</P>))}
      <Button kind="plain" icon="plus" label={t('Ask for an account or a loan')} onPress={() => go.main('Apply')} />
    </Screen>
  );
}

export function RequestPage() {
  const go = useGo();
  const { id } = useParams('RequestPage');
  const list = useRequests();
  const products = useMine<{ items: Product[] }>('/products');
  const w = useWork();
  const [sure, setSure] = useState(false);
  const r = list.data?.items.find((x) => x.id === id);
  if (!r) return <Screen title={t('Request')} onBack={go.back}>{loaded(list, () => <P center>{t('This is not there any more.')}</P>)}</Screen>;
  const d = r.details;
  const product = products.data?.items.find((p) => p.id === r.product_id);
  const facts = ([
    [t('Number'), r.number], [t('Sent'), momentText(r.asked_at)], [t('Amount'), d.amount && amountText(d.amount)], [product?.unit && r.what !== 'loan' ? t('Time') : t('Number of payments'), d.count && (product?.unit && r.what !== 'loan' ? timeText(d.count, product.unit) : String(d.count))],
    [t('Number of shares'), d.shares && String(d.shares)], [t('What is it for?'), d.purpose], [t('Your income in a month'), d.income && amountText(d.income)], [t('Your expenses in a month'), d.expenses && amountText(d.expenses)], [t('What is wrong'), d.field && fields().find((f) => f.id === d.field)?.label], [t('Your words'), d.note],
  ] as [string, string | undefined][]).filter((x): x is [string, string] => !!x[1]);
  const [tone, state] = requestState(r);
  const goes = requestGoesOn(r);
  const next = r.state === 'open' ? t('A person at your branch looks at it.') : r.stage === 'offer' ? t('Your branch said yes. Go there to sign the facts of the loan before you get the money.') : r.stage === 'ready' ? t('Everything is signed. You get the money soon.') : goes ? t('Your branch works on it. You get a message when something changes.') : '';
  return (
    <Screen title={requestTitle(r)} onBack={go.back}>
      <Group><Row icon={r.what === 'data' ? 'pencil' : kindIcon[r.what]} title={requestTitle(r)} sub={r.answered_on ? dayText(r.answered_on) : undefined} chip={[tone, state]} /></Group>
      {r.answer ? <Note kind={r.state === 'refused' ? 'warn' : 'info'}>{r.answer}</Note> : null}
      {next ? <P>{next}</P> : null}
      <Facts rows={facts} />
      {failed(w.error)}
      {goes ? (
        <Buttons>
          {product && r.state === 'open' && !sure ? <Button label={t('Change it')} onPress={() => go.to('ProductPage', { of: product, instead: r })} /> : null}
          {sure ? <><P>{t('Do you really want to take it back? You can ask again at any time.')}</P><Button kind="danger" label={w.busy ? t('One moment') : t('Yes, take it back')} disabled={w.busy} onPress={() => w.run(async () => { await mine('POST', `/requests/${r.id}/withdraw`); setSure(false); await list.again(); })} /><Button kind="plain" label={t('No, keep it')} onPress={() => setSure(false)} /></> : <Button kind="danger" label={t('Take it back')} onPress={() => setSure(true)} />}
        </Buttons>
      ) : null}
    </Screen>
  );
}

const useGuarantees = () => useMine<{ items: Guarantee[] }>('/guarantees');
const answerOf = (g: Guarantee): ['good' | 'wait' | 'info', string] => (g.answer === 'yes' ? ['good', t('You said yes')] : g.answer === 'no' ? ['info', t('You said no')] : ['wait', t('Waiting for you')]);
export function Guarantees() {
  const go = useGo();
  const list = useGuarantees();
  return (
    <Screen title={t('Guarantees')} onBack={go.back}>
      <P>{t('Who guarantees for a loan has to pay when the other one does not. Nobody can guarantee in your name without your yes.')}</P>
      {loaded(list, ({ items }) => (items.length ? <Group>{items.map((g) => <Row key={g.id} icon="shield-check" title={g.borrower} sub={t('You would stand for {amount}', { amount: `${g.currency} ${amountText(g.amount)}` })} chip={answerOf(g)} right={null} onPress={() => go.to('Guarantee', { id: g.id })} />)}</Group> : <P center>{t('Nobody asks you now.')}</P>))}
    </Screen>
  );
}
/** The yes of a guarantor needs the PIN, because it can cost money. */
export function GuaranteePage() {
  const go = useGo();
  const { id } = useParams('Guarantee');
  const list = useGuarantees();
  const [reply, setReply] = useState<boolean>();
  const g = list.data?.items.find((x) => x.id === id);
  if (!g) return <Screen title={t('Guarantee')} onBack={go.back}>{loaded(list, () => <P center>{t('This is not there any more.')}</P>)}</Screen>;
  const money = (x: string) => `${g.currency} ${amountText(x)}`;
  if (reply !== undefined) return <PinPage title={t('Enter your PIN')} sub={reply ? t('You guarantee {amount} for {name}.', { amount: money(g.amount), name: g.borrower }) : t('You do not guarantee for {name}.', { name: g.borrower })} onBack={() => setReply(undefined)} onFull={async (pin) => {
    try { await mine('POST', `/guarantees/${g.id}`, { yes: reply, pin } satisfies Input['guarantee']); } catch (e) { return why(e); }
    buzz('success');
    setReply(undefined);
    await list.again();
  }} />;
  return (
    <Screen title={t('Guarantee')} onBack={go.back}>
      <Card><Big value={money(g.amount)}><Txt size={14.5} c={color.sub} center>{t('you would stand for')}</Txt></Big><Facts bare rows={[[t('Who asks'), g.borrower], [t('Loan'), g.product], [t('The whole loan'), money(g.loan)], [t('Your answer'), answerOf(g)[1]]]} /></Card>
      <Note kind="warn">{t('When {name} does not pay, you have to pay up to this amount. Say yes only when you know the person and can pay it.', { name: g.borrower })}</Note>
      {g.may_answer ? <Buttons>{g.answer === 'yes' ? null : <Button label={t('Yes, I guarantee')} onPress={() => setReply(true)} />}{g.answer === 'no' ? null : <Button kind="danger" label={t('No, I do not')} onPress={() => setReply(false)} />}</Buttons> : <P>{t('The branch decided about this loan. To change your answer, please go to a branch.')}</P>}
    </Screen>
  );
}
