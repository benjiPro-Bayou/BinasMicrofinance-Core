import React from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { Bar, Button, Card, DOTS, Eye, Facts, Figure, Group, H, IconGrid, Note, P, Pairs, Row, Screen, Txt, color, tick } from '@binas/ui-mobile';
import type { LoanPage } from '../../data/server';
import { useMine } from '../../data/mine';
import { useSeen } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { Charges } from '../accounts/pages';
import { LineRows } from '../accounts/lines';
import { moneyOf, useAccounts } from '../accounts/cards';
import { loaded } from '../loaded';
import { amountText, dayText, isZero } from '../say';

const useLoan = (id: string) => useMine<LoanPage>(`/loans/${id}`);

export function Loan() {
  const go = useGo();
  const { id } = useParams('Loan');
  const page = useLoan(id);
  const accounts = useAccounts();
  const { seen, flip } = useSeen();
  const a = page.data?.account ?? accounts.data?.items.find((x) => x.id === id);
  const on = seen(id);
  const show = (amount: string) => (on ? amountText(amount) : DOTS);
  const linesKey = `lines-${id}`;
  if (!a) return <Screen title={t('Loan')} onBack={go.back}>{loaded(page, () => null)}</Screen>;
  const p = page.data;
  return (
    <Screen title={a.product} onBack={go.back} hero={<Figure label={t('You owe')} eye={<Eye on={on} of={t('what you owe')} tone="onDark" onPress={() => flip(id)} />} value={moneyOf(a, a.balance, on)} facts={[[a.next_on ? t('Next {when}', { when: dayText(a.next_on) }) : t('Next'), a.next_amount ? amountText(a.next_amount) : t('None')], [t('Paid'), p ? t('{n} of {all}', { n: p.paid_payments, all: p.payments }) : '…']]} />}>
      {a.late ? <Note kind="warn">{t('{amount} is late. Please pay it as soon as you can, or talk to your branch.', { amount: moneyOf(a, a.late) })}</Note> : null}
      {a.state === 'active' ? <Button label={t('Pay this loan')} onPress={() => go.to('Repay', { id })} /> : null}
      <IconGrid cols={3} cells={[{ icon: 'calendar', label: t('Plan'), onPress: () => go.to('Plan', { id }) }, { icon: 'file-text', label: t('Statement'), onPress: () => go.to('Statement', { id }) }, { icon: 'circle-question-mark', label: t('Report a problem'), onPress: () => go.to('ComplaintNew', { said: `${a.product} ${a.number}: ` }) }]} />
      {loaded(page, (d) => (
        <>
          <Card style={{ gap: 12 }}>
            <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}><Txt size={14} c={color.sub}>{t('Payments done')}</Txt><Txt size={14.5} w="semi">{t('{n} of {all}', { n: d.paid_payments, all: d.payments })}</Txt></View>
            <Bar value={d.payments ? d.paid_payments / d.payments : 0} />
            <Facts bare rows={[[t('To pay until the end, with interest'), show(d.open)], [t('Paid until now'), show(d.paid.total)]]} />
          </Card>
          <Pairs rows={[[t('Number'), a.number], [t('Paid out on'), dayText(a.opened_on)], [t('Loan'), amountText(a.amount ?? '0')], [t('Interest'), t('{rate}% a year', { rate: d.rate })], [t('Interest in all'), amountText(d.charged.interest)], [t('Fees and penalties'), amountText(d.charged.fees)]]} />
          {d.share ? <Note>{t('Each evening {n}% of what came into this account that day pays the loan back.', { n: d.share })}</Note> : null}
          {d.give_back_until ? <Button kind="plain" label={t('Give the loan back')} onPress={() => go.to('GiveBack', { id })} /> : null}
          <Charges list={d.fees} currency={a.currency} />
          {d.guarantors.length ? <><H>{t('Guarantors')}</H><Facts rows={d.guarantors.map((g) => [g.name, `${a.currency} ${amountText(g.amount)}`])} /></> : null}
          <H eye={d.lines.length ? <Eye on={seen(linesKey)} of={t('the amounts of the payments')} onPress={() => flip(linesKey)} /> : undefined}>{t('Latest')}</H>
          {d.lines.length ? <LineRows rows={d.lines.map((line) => ({ line, of: a }))} seen={seen(linesKey)} /> : <P>{t('Nothing here yet.')}</P>}
          <Button kind="plain" icon="file-text" label={t('See older payments')} onPress={() => go.to('Statement', { id })} />
        </>
      ))}
    </Screen>
  );
}

/** What to pay on which day. What was paid is hidden like all other past payments. */
export function Plan() {
  const go = useGo();
  const { id } = useParams('Plan');
  const page = useLoan(id);
  const today = useAccounts().data?.today ?? '';
  const { seen, flip } = useSeen();
  const on = seen(`plan-${id}`);
  const next = page.data?.plan.find((x) => !x.done_on)?.number;
  return (
    <Screen title={t('Plan of payments')} onBack={go.back} actions={[{ icon: on ? 'eye' : 'eye-off', label: on ? t('Hide {what}', { what: t('the amounts') }) : t('Show {what}', { what: t('the amounts') }), onPress: () => { tick(); flip(`plan-${id}`); } }]}>
      {loaded(page, (d) => (
        <Group>{d.plan.map((r) => {
          const done = !!r.done_on;
          const show = (amount: string) => (done && !on ? DOTS : amountText(amount));
          const parts = [t('Loan {amount}', { amount: show(r.principal) }), t('Interest {amount}', { amount: show(r.interest) }), isZero(r.fees) ? '' : t('Fees {amount}', { amount: show(r.fees) })].filter(Boolean).join(', ');
          return <Row key={r.number} letters={String(r.number)} title={dayText(r.due_on)} sub={parts} value={show(r.total)} chip={done ? ['good', t('Paid')] : r.due_on < today ? ['bad', t('Late')] : r.number === next ? ['info', t('Next')] : undefined} />;
        })}</Group>
      ))}
    </Screen>
  );
}
