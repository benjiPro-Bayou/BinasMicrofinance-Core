'use client';

import { useState } from 'react';
import { budgetNow, category, isZero, leftText, monthText, plainAmount, type Budget as Item, type Budgets, type Input, type Payments } from '@binas/client-parts';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, Card, CheckField, SelectField, Table } from '@binas/ui-web';
import { useAccounts } from '../shared/accounts';
import { Box, Failed, Form, Go, loaded, MoneyField, Page, Progress, Send, useMine, useMoney, useWork } from '../shared/kit';
import { mine } from '../shared/state';
import { MonthField, PaymentRows } from './payments';

/** What was spent for what, and how much of it was planned. The same as in the app. */
export function Budget() {
  const { accounts, today } = useAccounts();
  const now = today?.slice(0, 7) ?? '';
  const [chosen, setChosen] = useState('');
  const month = chosen || now;
  const page = useMine<Budgets>(month ? `/budgets${month === now ? '' : `?month=${month}`}` : null);
  const paid = useMine<Payments>(month ? `/payments?month=${month}` : null);
  const [open, setOpen] = useState<Item>();
  const [look, setLook] = useState<Item['category']>();
  const { show, hide } = useMoney();
  return (
    <Page title={t('Budget')}>
      <p>{t('Choose how much you want to spend for something in a month. We tell you before it is used up. A budget never stops a payment.')}</p>
      {loaded(accounts, (a) => <div className="narrow"><MonthField today={a.today} value={month} onChange={setChosen} /></div>)}
      {loaded(page, (d) => (
        <Table label={`${t('Budget')}, ${monthText(d.month)}`} rows={d.items} rowKey={(b) => b.category} empty={t('There is no budget in this month.')} columns={[
          { name: t('For'), cell: (b) => <button type="button" className="text-button" onClick={() => setLook(b.category)}>{category(b.category).name()}</button> }, { name: t('Spent'), right: true, cell: (b) => show(b.spent) }, { name: t('Budget'), right: true, cell: (b) => (b.limit ? show(b.limit) : t('None')) },
          { name: t('Used'), cell: (b) => { const n = budgetNow(b); return n ? <div style={{ minWidth: 110 }}><Progress percent={n.percent} over={n.over} label={t('{name}, {percent}% used', { name: category(b.category).name(), percent: n.percent })} /><small className="soft">{hide ? `${n.percent}%` : leftText(n)}</small></div> : ''; } },
          ...(month === now ? [{ name: t('Change'), cell: (b: Item) => <Button onClick={() => setOpen(b)}>{b.limit ? t('Change') : t('Set')}</Button> }] : []),
        ]} />
      ))}
      <p className="soft">{t('Payments from the app and from here count, with their fees. Money between your own accounts, loan payments, exchange and cash do not.')}</p>
      {look && loaded(paid, ({ items }) => <Card title={`${category(look).name()}, ${monthText(month)}`}><PaymentRows rows={items.filter((r) => r.category === look)} label={category(look).name()} empty={t('Nothing here yet.')} /><p className="soft">{t('Is a payment in the wrong place? Open it and change what it was for.')}</p></Card>)}
      {open && page.data && <Change of={open} currency={page.data.currency} onClose={() => setOpen(undefined)} done={async () => { await page.again(); setOpen(undefined); }} />}
    </Page>
  );
}
function Change({ of: b, currency, done, onClose }: { of: Item; currency: string; done: () => Promise<void>; onClose: () => void }) {
  const w = useWork();
  const [f, setF] = useState({ text: b.limit ? typedMoney(b.limit) : '', level: b.level ?? 80, same: b.limit ? !!b.repeats : true });
  const limit = plainAmount(f.text);
  const save = (input: Omit<Input['budget'], 'category'>) => w.run(async () => { await mine('PUT', '/budgets', { category: b.category, ...input } satisfies Input['budget']); await done(); });
  return (
    <Box title={category(b.category).name()} onClose={onClose}>
      <Form label={category(b.category).name()} onSend={() => { if (limit && !isZero(limit)) void save({ limit, level: f.level as 80, repeats: f.same }); }}>
        <MoneyField label={t('Limit in a month, {currency}', { currency })} value={f.text} onChange={(text) => setF({ ...f, text })} />
        <SelectField label={t('Tell me when so much is used')} value={String(f.level)} options={[50, 80, 90].map((n) => ({ value: String(n), name: `${n}%` }))} onChange={(e) => setF({ ...f, level: Number(e.target.value) as 80 })} />
        <CheckField label={t('The same limit every month')} checked={f.same} onChange={(e) => setF({ ...f, same: e.target.checked })} />
        <Failed text={w.error} />
        <div className="row"><Send label={t('Save')} busy={w.busy} off={!limit || isZero(limit)} />{b.limit && <Go look="danger" label={t('Remove this budget')} busy={w.busy} onClick={() => void save({})} />}</div>
      </Form>
    </Box>
  );
}
