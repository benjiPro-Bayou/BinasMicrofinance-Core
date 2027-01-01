'use client';

import Link from 'next/link';
import { ArrowLeftRight, Banknote, FileText, HandCoins, Receipt, TriangleAlert } from 'lucide-react';
import { amountText, dayText, percentOf, addAmounts, requestState, requestTitle, sumOf, type Account, type Guarantee, type LoanPage, type Menu, type Request, type Surveys } from '@binas/client-parts';
import { t } from '@binas/languages';
import { ButtonLink, Card, Figures, Note, Tiles, type Figure } from '@binas/ui-web';
import { hrefOf, useAccounts } from '../shared/accounts';
import { empty, List, loaded, Page, Progress, useMine, useMoney } from '../shared/kit';
import { allowed } from '../shared/menu';
import { useBank } from '../shared/state';
import { Lines, useLatest } from './accounts';

export function Home() {
  const { me, language } = useBank();
  const { accounts, cards, own } = useAccounts();
  const { money } = useMoney();
  const rows = useLatest(own, 6);
  const requests = useMine<{ items: Request[] }>('/requests');
  const guarantees = useMine<{ items: Guarantee[] }>('/guarantees');
  const surveys = useMine<Surveys>('/surveys');
  const menu = useMine<Menu>(`/menu?language=${language}`).data;
  const may = (path: string) => allowed(menu, path);
  const loan = own.find((a) => a.kind === 'loan' && a.state === 'active');
  const shown = own.filter((a) => !a.card?.hidden);
  const figures = (list: Account[], name: string, href: string): Figure[] => [...new Set(list.map((a) => a.currency))].map((c) => ({ name, href, value: money(c, sumOf(list, c, 'balance')), note: list.length === 1 ? list[0]!.product : t('{n} accounts', { n: list.filter((a) => a.currency === c).length }) }));
  const asks = guarantees.data?.items.find((g) => g.answer === 'waiting' && g.may_answer);
  const open = requests.data?.items.filter((r) => r.state === 'open' || r.state === 'working').slice(0, 3) ?? [];
  const names = new Map(rows?.map(({ line, of }) => [line, own.find((a) => a.id === of.id)?.product ?? of.product]));
  return (
    <Page title={t('Hello {name}.', { name: me!.name.split(' ')[0]! })} right={<>{may('/send') && <ButtonLink look="main" icon={ArrowLeftRight} href="/send">{t('Send money')}</ButtonLink>}{loan && <ButtonLink icon={HandCoins} href={`/loans/${loan.id}?pay=1`}>{t('Pay the loan')}</ButtonLink>}</>}>
      {me!.lower_until && me!.lower_most && <Note>{t('Until {day} at most {amount} can leave in a day, because you are new in online banking.', { day: dayText(me!.lower_until), amount: `${me!.lower_currency ?? ''} ${amountText(me!.lower_most)}` })}</Note>}
      {own.filter((a) => a.late).map((a) => <Note key={a.id} tone="bad">{t('{amount} is late. Please pay it as soon as you can, or talk to your branch.', { amount: money(a.currency, a.late) })} <Link href={hrefOf(a)}>{a.product}</Link></Note>)}
      {asks && <Note tone="wait">{t('{name} asks you to guarantee for a loan.', { name: asks.borrower })} <Link href="/guarantees">{t('Answer')}</Link></Note>}
      {cards.data?.lost && <Note tone="wait">{t('The account that paid by itself cannot be used any more. Choose another one.')} <Link href="/cards">{t('How accounts show')}</Link></Note>}
      {!!surveys.data?.items.length && may('/surveys') && <Note>{t('We have some questions to you.')} <Link href="/surveys">{t('Answer')}</Link></Note>}
      {loaded(accounts, () => (own.length ? (
        <Figures items={[...figures(shown.filter((a) => a.kind === 'savings'), t('Savings'), '/accounts'), ...figures(shown.filter((a) => a.kind === 'fixed_deposit' || a.kind === 'recurring_deposit'), t('Deposits'), '/accounts'), ...figures(shown.filter((a) => a.kind === 'loan'), t('Still owed'), '/loans'), ...figures(shown.filter((a) => a.kind === 'share'), t('Shares'), '/accounts')]} />
      ) : empty(t('You have no account that can be used here. Please ask your branch.'))))}
      <Tiles items={[
        { icon: ArrowLeftRight, name: t('Between my accounts'), href: '/send/own' }, { icon: Receipt, name: t('Bills and airtime'), href: '/bills' }, { icon: FileText, name: t('Statements'), href: '/statements' }, { icon: Banknote, name: t('Ask for a loan'), href: '/apply/loan' }, { icon: TriangleAlert, name: t('Help'), href: '/help' },
      ].filter((x) => may(x.href))} />
      <div className={loan || open.length ? 'beside' : undefined}>
        <section className="stack"><h2>{t('Latest')}</h2>{rows ? <Lines rows={rows.map((x) => x.line)} of={(l) => names.get(l) ?? ''} /> : empty(t('One moment'))}</section>
        <div className="stack" hidden={!loan && !open.length}>
          {loan && <LoanCard of={loan} />}
          {open.length > 0 && <Card title={t('My requests')}><List items={open.map((r) => ({ key: r.id, title: requestTitle(r), sub: `${r.details.amount ? `${amountText(r.details.amount)}, ` : ''}${dayText(r.asked_at)}`, chip: requestState(r), href: '/requests' }))} /></Card>}
        </div>
      </div>
    </Page>
  );
}
function LoanCard({ of: a }: { of: Account }) {
  const page = useMine<LoanPage>(`/loans/${a.id}`);
  const { money } = useMoney();
  return (
    <Card title={a.product}>
      {loaded(page, (p) => {
        const paid = addAmounts([p.account.amount ?? '0', `-${p.account.balance}`]);
        const percent = percentOf(paid, p.account.amount ?? '0');
        return <><Progress percent={percent} label={t('Paid back')} /><p>{t('{percent}% of the loan is paid back.', { percent })}</p>{p.account.next_on && <p>{t('Next payment')}: <strong>{money(a.currency, p.account.next_amount)}</strong>, {dayText(p.account.next_on)}</p>}<ButtonLink href={`/loans/${a.id}`}>{t('See the loan')}</ButtonLink></>;
      })}
    </Card>
  );
}
