'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { amountText, dayText, fields, isZero, kindName, momentText, newId, oftenText, plainAmount, requestGoesOn, requestState, requestTitle, timeText, type Input, type LoanCost, type MyData, type Product, type Request } from '@binas/client-parts';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, ButtonLink, Card, CheckField, Figures, Note, SelectField, Table, TextArea, TextField } from '@binas/ui-web';
import { empty, Failed, Form, handed, Go, List, loaded, MoneyField, Page, Pairs, Send, State, useMine, useWork, type Pair } from '../shared/kit';
import { mine } from '../shared/state';

type What = 'loan' | 'savings' | 'deposit' | 'shares';
const kinds: Record<What, Product['kind'][]> = { loan: ['loan'], savings: ['savings'], deposit: ['fixed_deposit', 'recurring_deposit'], shares: ['share'] };
const useProducts = () => useMine<{ items: Product[] }>('/products');
const useRequests = () => useMine<{ items: Request[] }>('/requests');
const sub = (p: Product) => p.description ?? [p.rate ? t('{rate}% a year', { rate: p.rate }) : '', p.currency].filter(Boolean).join(', ');

/** What a client can ask for. */
export function Apply({ what }: { what: What }) {
  const products = useProducts();
  const title = { loan: t('Ask for a loan'), savings: t('New savings account'), deposit: t('New deposit'), shares: t('Buy shares') }[what];
  return (
    <Page title={title} right={<ButtonLink href="/requests">{t('My requests')}</ButtonLink>}>
      {loaded(products, ({ items }) => { const some = items.filter((p) => kinds[what].includes(p.kind)); return some.length ? <Card><List items={some.map((p) => ({ key: p.id, title: p.name, sub: sub(p), href: `/apply/product/${p.id}` }))} /></Card> : empty(t('There is nothing that you can ask for here now. Please ask your branch.')); })}
      <p className="soft">{t('A person at your branch looks at each request. You get a message with the answer.')}</p>
      <p className="soft">{t('A request that you send here also stands in the app, where you can change it or take it back.')}</p>
    </Page>
  );
}

export function ProductPage({ id }: { id: string }) {
  const products = useProducts();
  const requests = useRequests();
  const [old] = useState(() => handed.instead);
  const p = products.data?.items.find((x) => x.id === id);
  return <Page title={p?.name ?? t('Apply')} back={['/requests', t('My requests')]}>{loaded(products, () => (p ? <Ask key={p.id} of={p} instead={requests.data?.items.find((r) => !!old && r.id === old && r.product_id === id)} /> : empty(t('This is not there any more.'))))}</Page>;
}
/** One product, with what it costs, and the request for it. A loan shows its whole cost before anybody can ask for it. */
function Ask({ of: p, instead }: { of: Product; instead?: Request }) {
  const router = useRouter();
  const old = instead?.details;
  const loan = p.kind === 'loan';
  const share = p.kind === 'share';
  const [id] = useState(newId);
  const typed = (amount?: string) => (amount ? typedMoney(amount) : '');
  const [f, setF] = useState({ amount: typed(old?.amount ?? p.usual), count: String((share ? old?.shares : old?.count) ?? p.count_usual ?? ''), purpose: old?.purpose ?? '', income: typed(old?.income), expenses: typed(old?.expenses), note: old?.note ?? '' });
  const [cost, setCost] = useState<LoanCost>();
  const allowed = useMine<MyData>(loan ? '/my-data' : null);
  const [bureau, setBureau] = useState(false);
  const w = useWork();
  const put = (more: Partial<typeof f>) => { setF({ ...f, ...more }); if ('amount' in more || 'count' in more) setCost(undefined); };
  const n = Number(f.count) || undefined;
  const withAmount = loan || p.kind === 'fixed_deposit' || p.kind === 'recurring_deposit';
  const withTime = withAmount && p.count_usual !== undefined;
  const limits = p.least && p.most ? t('{least} to {most}', { least: amountText(p.least), most: amountText(p.most) }) : p.least ? t('{least} or more', { least: amountText(p.least) }) : undefined;
  const times = p.count_least !== undefined && p.count_most !== undefined ? (p.count_least === p.count_most ? String(p.count_least) : t('{least} to {most}', { least: p.count_least, most: p.count_most })) : undefined;
  const amount = plainAmount(f.amount);
  const ready = share ? !!n : !withAmount || (!!amount && !isZero(amount));
  const given = !!allowed.data?.permissions.find((x) => x.what === 'bureau')?.given;
  const digits = (text: string) => text.replace(/\D/g, '').slice(0, 4);
  const text = (x: string) => x.trim() || undefined;
  const send = () => w.run(async () => {
    if (loan && bureau && !given) await mine('PUT', '/my-data/permissions', { what: 'bureau', given: true });
    await mine('POST', '/requests', { id, what: p.kind, product_id: p.id, details: { amount: withAmount ? amount : undefined, count: withTime || loan ? n : undefined, shares: share ? n : undefined, purpose: loan ? text(f.purpose) : undefined, income: loan && f.income ? plainAmount(f.income) : undefined, expenses: loan && f.expenses ? plainAmount(f.expenses) : undefined, note: text(f.note) } } satisfies Input['request']);
    // The new one is there first, so nothing is lost when the old one cannot be taken back any more.
    if (instead) await mine('POST', `/requests/${instead.id}/withdraw`).catch(() => {});
    handed.instead = undefined;
    router.push('/requests');
  });
  return (
    <div className="beside">
      <section className="card">
        {p.description && <p>{p.description}</p>}
        <Pairs rows={[[t('Type'), kindName(p.kind)], !!p.rate && [t('Interest'), t('{rate}% a year', { rate: p.rate })], !!p.price && [t('Price of one'), `${p.currency} ${amountText(p.price)}`], !!p.unit && (loan || p.kind === 'recurring_deposit') && [t('You pay'), oftenText(p.every, p.unit)]]} />
        <Form label={p.name} onSend={() => { if (!ready) return; if (loan && !cost) void w.run(async () => setCost(await mine<LoanCost>('POST', '/loan-cost', { product_id: p.id, amount, count: n } satisfies Input['cost']))); else void send(); }}>
          {withAmount && <MoneyField label={p.kind === 'recurring_deposit' ? t('Amount each time, {currency}', { currency: p.currency }) : t('Amount, {currency}', { currency: p.currency })} value={f.amount} onChange={(x) => put({ amount: x })} hint={limits} />}
          {withTime && <TextField label={loan ? t('Number of payments') : t('Time, in {unit}', { unit: { days: t('days'), weeks: t('weeks'), months: t('months'), years: t('years') }[p.unit ?? 'months'] })} required inputMode="numeric" value={f.count} hint={times} onChange={(e) => put({ count: digits(e.target.value) })} />}
          {share && <TextField label={t('Number of shares')} required inputMode="numeric" value={f.count} hint={times} onChange={(e) => put({ count: digits(e.target.value) })} />}
          {loan && cost && (
            <>
              <TextField label={t('What is it for?')} maxLength={60} value={f.purpose} onChange={(e) => put({ purpose: e.target.value })} />
              <MoneyField required={false} label={t('Your income in a month')} value={f.income} onChange={(x) => put({ income: x })} />
              <MoneyField required={false} label={t('Your expenses in a month')} value={f.expenses} onChange={(x) => put({ expenses: x })} />
            </>
          )}
          {(!loan || cost) && <TextArea label={t('Note for the branch')} maxLength={500} value={f.note} onChange={(e) => put({ note: e.target.value })} />}
          {loan && cost && !given && <CheckField label={t('You may ask the credit bureau about my other loans')} checked={bureau} onChange={(e) => setBureau(e.target.checked)} />}
          {loan && cost && <p>{t('This is a question and not a contract. Before you get the money, you sign the facts of the loan at your branch.')}</p>}
          <Failed text={w.error} />
          <Send label={loan && !cost ? t('See the cost') : t('Send the request')} busy={w.busy} off={!ready} />
        </Form>
      </section>
      {loan && <div className="stack">{cost ? <Cost of={cost} p={p} /> : <Card title={t('What it costs')}><p className="soft">{t('Write the amount and how many payments you want. Then you see all costs before you ask.')}</p></Card>}</div>}
    </div>
  );
}
function Cost({ of: c, p }: { of: LoanCost; p: Product }) {
  const [all, setAll] = useState(false);
  const money = (x: string) => `${c.currency} ${amountText(x)}`;
  const first = c.plan[0];
  return (
    <Card title={t('What it costs')}>
      {first && <Figures items={[{ name: oftenText(p.every, p.unit), value: money(first.total) }, { name: t('You pay back in all'), value: money(c.repaid) }]} />}
      <Pairs rows={[[t('You get'), money(c.payout)], !isZero(c.apart) && [t('You pay at the start'), money(c.apart)], [t('Number of payments'), c.plan.length], [t('Interest in all'), money(c.interest)], [t('Fees and taxes in all'), money(c.fees)], [t('The loan costs you'), money(c.cost)], [t('Interest in a year'), `${c.rate}%`], [t('Whole cost in a year'), `${c.true_rate}%`], ...c.start_fees.map((x): Pair => [x.name, money(x.amount)])]} />
      {c.later.length > 0 && <Note>{t('More can come later: {what}.', { what: c.later.join(', ') })}</Note>}
      {all ? <Table label={t('Plan of payments')} rows={c.plan} rowKey={(r) => String(r.number)} empty="" columns={[{ name: t('Due on'), cell: (r) => dayText(r.due_on) }, { name: t('Of the loan'), right: true, cell: (r) => amountText(r.principal) }, { name: t('To pay'), right: true, cell: (r) => amountText(r.total) }]} /> : <Button onClick={() => setAll(true)}>{t('See every payment')}</Button>}
      <p className="soft">{t('This is how it is when the loan is paid out today. Your branch tells you the final numbers.')}</p>
    </Card>
  );
}

/** What a loan would cost, without asking for it. */
export function Calculator() {
  const products = useProducts();
  const [id, setId] = useState('');
  const [f, setF] = useState<{ amount?: string; count?: string }>({});
  const [cost, setCost] = useState<LoanCost>();
  const w = useWork();
  return (
    <Page title={t('What a loan costs')}>
      {loaded(products, ({ items }) => {
        const loans = items.filter((p) => p.kind === 'loan');
        const p = loans.find((x) => x.id === id) ?? loans[0];
        if (!p) return empty(t('There is nothing that you can ask for here now. Please ask your branch.'));
        const amount = f.amount ?? typedMoney(p.usual ?? '');
        const count = f.count ?? String(p.count_usual ?? '');
        return (
          <div className="beside">
            <section className="card">
              <Form label={t('What a loan costs')} onSend={() => w.run(async () => setCost(await mine<LoanCost>('POST', '/loan-cost', { product_id: p.id, amount: plainAmount(amount), count: Number(count) || undefined } satisfies Input['cost'])))}>
                <SelectField label={t('Loan')} value={p.id} options={loans.map((x) => ({ value: x.id, name: x.name }))} onChange={(e) => { setId(e.target.value); setF({}); setCost(undefined); }} />
                <MoneyField label={t('Amount, {currency}', { currency: p.currency })} value={amount} onChange={(x) => { setF({ ...f, amount: x }); setCost(undefined); }} hint={p.least && p.most ? t('{least} to {most}', { least: amountText(p.least), most: amountText(p.most) }) : undefined} />
                <TextField label={t('Number of payments')} inputMode="numeric" value={count} onChange={(e) => { setF({ ...f, count: e.target.value.replace(/\D/g, '').slice(0, 4) }); setCost(undefined); }} />
                <Failed text={w.error} />
                <div className="row"><Send label={t('See the cost')} busy={w.busy} off={!plainAmount(amount)} /><ButtonLink href={`/apply/product/${p.id}`}>{t('Ask for this loan')}</ButtonLink></div>
              </Form>
            </section>
            <div className="stack">{cost && <Cost of={cost} p={p} />}</div>
          </div>
        );
      })}
    </Page>
  );
}

/** What was asked for, here or in the app, and how far it is. */
export function Requests() {
  const router = useRouter();
  const list = useRequests();
  const products = useProducts();
  const [open, setOpen] = useState('');
  const [sure, setSure] = useState(false);
  const w = useWork();
  return (
    <Page title={t('My requests')} right={<ButtonLink look="main" href="/apply/loan">{t('Ask for a loan')}</ButtonLink>}>
      {loaded(list, ({ items }) => {
        const r = items.find((x) => x.id === open);
        const d = r?.details;
        const product = products.data?.items.find((p) => p.id === r?.product_id);
        return (
          <>
            {r && d && (
              <section className="card" aria-label={requestTitle(r)}>
                <div className="card-head"><h2>{requestTitle(r)}</h2><State of={requestState(r)} /></div>
                {r.answer && <Note tone={r.state === 'refused' ? 'wait' : 'info'}>{r.answer}</Note>}
                <p>{r.state === 'open' ? t('A person at your branch looks at it.') : r.stage === 'offer' ? t('Your branch said yes. Go there to sign the facts of the loan before you get the money.') : r.stage === 'ready' ? t('Everything is signed. You get the money soon.') : requestGoesOn(r) ? t('Your branch works on it. You get a message when something changes.') : ''}</p>
                <Pairs rows={[
                  [t('Number'), r.number], [t('Sent'), momentText(r.asked_at)], !!d.amount && [t('Amount'), amountText(d.amount)], !!d.count && [product?.unit && r.what !== 'loan' ? t('Time') : t('Number of payments'), product?.unit && r.what !== 'loan' ? timeText(d.count, product.unit) : d.count], !!d.shares && [t('Number of shares'), d.shares], [t('What is it for?'), d.purpose],
                  !!d.income && [t('Your income in a month'), amountText(d.income)], !!d.expenses && [t('Your expenses in a month'), amountText(d.expenses)], [t('What is wrong'), d.field && fields().find((x) => x.id === d.field)?.label], [t('Your words'), d.note],
                ]} />
                <Failed text={w.error} />
                <div className="row">
                  {product && r.state === 'open' && !sure && <Button look="main" onClick={() => { handed.instead = r.id; router.push(`/apply/product/${product.id}`); }}>{t('Change it')}</Button>}
                  {requestGoesOn(r) && (sure ? <><Go look="danger" label={t('Yes, take it back')} busy={w.busy} onClick={() => w.run(async () => { await mine('POST', `/requests/${r.id}/withdraw`); setSure(false); await list.again(); })} /><Button onClick={() => setSure(false)}>{t('No, keep it')}</Button></> : <Button look="danger" onClick={() => setSure(true)}>{t('Take it back')}</Button>)}
                  <Button onClick={() => setOpen('')}>{t('Close')}</Button>
                </div>
              </section>
            )}
            <Table label={t('My requests')} rows={items} rowKey={(x) => x.id} empty={t('You have asked for nothing yet.')} columns={[{ name: t('What'), cell: (x) => <button type="button" className="text-button" onClick={() => { setOpen(x.id); setSure(false); }}>{requestTitle(x)}</button> }, { name: t('Number'), cell: (x) => x.number }, { name: t('Amount'), right: true, cell: (x) => (x.details.amount ? amountText(x.details.amount) : '') }, { name: t('Sent'), cell: (x) => dayText(x.asked_at) }, { name: t('State'), cell: (x) => <State of={requestState(x)} /> }]} />
            <p className="soft">{t('What you started here goes on in the app, and the other way round.')}</p>
          </>
        );
      })}
    </Page>
  );
}
