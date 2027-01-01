'use client';

import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { Download } from 'lucide-react';
import { dayText, kindName, periods, type Input, type Statement, type StatementFile, type Statements as Ready, type Year } from '@binas/client-parts';
import { addMonthsToDay, type Day } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Button, Card, CheckField, Fields, Figures, Note, Pills, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import { useAccounts, type Own } from '../shared/accounts';
import { Box, empty, Failed, loaded, Page, Send, Form, save, useMine, useMoney, useWork } from '../shared/kit';
import { mine } from '../shared/state';
import { Lines } from './accounts';

/** The PDF opens only with a password that the client chooses here. We do not keep it. */
function FileBox({ sub, make, onClose }: { sub: string; make: (password: string) => Promise<StatementFile>; onClose: () => void }) {
  const [word, setWord] = useState('');
  const [made, setMade] = useState<StatementFile>();
  const w = useWork();
  return (
    <Box title={t('Statement as PDF')} onClose={onClose}>
      <p>{sub}</p>
      {made ? <><Note tone="good">{t('Your statement is ready')}. {t('Its number is {number}.', { number: made.number })}</Note><Button icon={Download} onClick={() => save(made)}>{t('Save it once more')}</Button></> : (
        <Form label={t('Statement as PDF')} onSend={() => { if (word.length >= 6) void w.run(async () => { const f = await make(word); save(f); setMade(f); }); }}>
          <TextField label={t('Password for the file')} required type="password" autoComplete="new-password" maxLength={60} value={word} onChange={(e) => setWord(e.target.value)} hint={t('At least 6 letters or digits. The file opens only with it, and we cannot find it again.')} />
          <Failed text={w.error} />
          <Send label={t('Download')} busy={w.busy} off={word.length < 6} />
        </Form>
      )}
      <p className="soft">{t('Whoever gets the file can check its number on our website.')}</p>
    </Box>
  );
}

export function Statements() {
  const asked = useSearchParams().get('account') ?? '';
  const { accounts, own, today } = useAccounts();
  const list = own.filter((a) => a.kind !== 'share');
  return (
    <Page title={t('Statements')}>
      {loaded(accounts, () => (list.length && today ? (
        <Tabs label={t('Statements')} items={[{ name: t('From a day to a day'), content: <Of list={list} asked={asked} today={today} /> }, { name: t('Each month'), content: <Monthly list={list} /> }]} />
      ) : empty(t('You have no account that can be used here. Please ask your branch.'))))}
    </Page>
  );
}
function Of({ list, asked, today }: { list: Own[]; asked: string; today: Day }) {
  const [id, setId] = useState(list.some((a) => a.id === asked) ? asked : list[0]!.id);
  const a = list.find((x) => x.id === id) ?? list[0]!;
  const quick = periods(today, a.opened_on);
  const [days, setDays] = useState<{ from: Day; until: Day }>({ from: quick[0]!.from, until: today });
  const [file, setFile] = useState(false);
  const { money, show } = useMoney();
  const { from, until } = days;
  const loan = a.kind === 'loan';
  const bad = !from || !until ? t('Choose the days') : from > until ? t('The first day is after the last day. Change one of them.') : until > today ? t('The last day is after today. Choose an earlier one.') : from < a.opened_on ? t('The account was not open on the first day. Choose a later one.') : until >= addMonthsToDay(from, 12) ? t('One statement can have 12 months at most. Choose a shorter time.') : '';
  const page = useMine<Statement>(bad ? null : `/statement?account=${a.id}&from=${from}&until=${until}`);
  return (
    <div className="stack">
      <div className="card">
        <Fields>
          <SelectField label={t('Account')} value={a.id} options={list.map((x) => ({ value: x.id, name: `${x.product} ${x.number}` }))} onChange={(e) => { const next = list.find((x) => x.id === e.target.value)!; setId(next.id); setDays({ from: periods(today, next.opened_on)[0]!.from, until: today }); }} />
          <TextField label={t('From')} type="date" value={from} min={a.opened_on} max={today} onChange={(e) => setDays({ ...days, from: e.target.value })} />
          <TextField label={t('Until')} type="date" value={until} min={a.opened_on} max={today} onChange={(e) => setDays({ ...days, until: e.target.value })} />
        </Fields>
        <Pills label={t('Time')} value={quick.find((q) => q.from === from && q.until === until)?.id ?? ''} options={quick.map((q) => ({ value: q.id, name: q.name }))} onChange={(x) => { const q = quick.find((y) => y.id === x)!; setDays({ from: q.from, until: q.until }); }} />
        {bad && <Note tone="bad">{bad}</Note>}
      </div>
      {!bad && loaded(page, (s) => (
        <>
          <Figures items={[{ name: t('At the start, {when}', { when: dayText(s.from) }), value: money(a.currency, s.start) }, { name: loan ? t('Borrowed') : t('Money in'), value: show(s.in) }, { name: loan ? t('Paid back') : t('Money out'), value: show(s.out) }, { name: t('At the end, {when}', { when: dayText(s.until) }), value: money(a.currency, s.end) }]} />
          <div className="row"><Button look="main" icon={Download} onClick={() => setFile(true)}>{t('Statement as PDF')}</Button></div>
          <Lines rows={[...s.lines].reverse()} loan={loan} below />
        </>
      ))}
      {file && <FileBox sub={`${a.product} ${a.number}, ${dayText(from)} – ${dayText(until)}`} onClose={() => setFile(false)} make={(password) => mine<StatementFile>('POST', '/statement/file', { account: a.id, from, until, password, language: currentLanguage() } satisfies Input['file'])} />}
      <p className="soft">{t('Do you need it on paper with a stamp? Ask at a branch.')}</p>
    </div>
  );
}
/** Statements that come by themselves after each month. */
function Monthly({ list }: { list: Own[] }) {
  const page = useMine<Ready>('/statements');
  const w = useWork();
  const [file, setFile] = useState<Ready['items'][number]>();
  const named = (id: string) => { const a = list.find((x) => x.id === id); return a ? `${a.product} ${a.number}` : ''; };
  return loaded(page, (d) => (
    <>
      <Card title={t('Make one by itself after each month')}>
        <p>{t('You get a message when it is ready. It waits here, and no file is sent by email.')}</p>
        {list.filter((a) => a.state === 'active').map((a) => <CheckField key={a.id} label={`${a.product} ${a.number}`} checked={d.monthly.includes(a.id)} disabled={w.busy} onChange={(e) => { const on = e.target.checked; void w.run(async () => { await mine('PUT', '/statements/monthly', { account_id: a.id, on }); await page.again(); }); }} />)}
        <Failed text={w.error} />
      </Card>
      <Table label={t('Earlier statements')} rows={d.items} rowKey={(x) => x.account_id + x.from} empty={t('None is ready yet. The first one comes after the end of the month.')} columns={[{ name: t('Time'), cell: (x) => `${dayText(x.from)} – ${dayText(x.until)}` }, { name: t('Account'), cell: (x) => named(x.account_id) }, { name: t('Made on'), cell: (x) => dayText(x.made_on) }, { name: t('File'), cell: (x) => <Button icon={Download} onClick={() => setFile(x)}>{t('Download')}</Button> }]} />
      {file && <FileBox sub={`${named(file.account_id)}, ${dayText(file.from)} – ${dayText(file.until)}`} onClose={() => setFile(undefined)} make={(password) => mine<StatementFile>('POST', '/statement/file', { account: file.account_id, from: file.from, until: file.until, password, language: currentLanguage() } satisfies Input['file'])} />}
    </>
  ));
}

/** What the tax office wants to know of one year. */
export function YearPage() {
  const { accounts, today } = useAccounts();
  const now = Number((today ?? new Date().toISOString()).slice(0, 4));
  const [year, setYear] = useState(0);
  const at = year || now - 1;
  const page = useMine<Year>(today ? `/year?year=${at}` : null);
  const [file, setFile] = useState(false);
  const { money, show } = useMoney();
  return (
    <Page title={t('For the tax office')} right={page.data && <Button look="main" icon={Download} onClick={() => setFile(true)}>{t('Statement as PDF')}</Button>}>
      <p>{t('The interest and the balances of one year, for your tax declaration.')}</p>
      <div className="narrow"><SelectField label={t('Year')} value={String(at)} options={[0, 1, 2, 3, 4, 5].map((n) => ({ value: String(now - n), name: String(now - n) }))} onChange={(e) => setYear(Number(e.target.value))} /></div>
      {loaded(accounts, () => loaded(page, (y) => (
        <>
          {!y.over && <Note tone="wait">{t('This year has not ended. The numbers can still change.')}</Note>}
          <Table label={t('For the tax office')} rows={y.items} rowKey={(x) => x.number} empty={t('Nothing in this year.')} columns={[{ name: t('Account'), cell: (x) => `${x.product} ${x.number}` }, { name: t('Type'), cell: (x) => kindName(x.kind) }, { name: t('Interest we paid'), right: true, cell: (x) => (x.kind === 'loan' || !x.interest ? '' : show(x.interest)) }, { name: t('Tax taken from it'), right: true, cell: (x) => (x.tax ? show(x.tax) : '') }, { name: t('Interest you paid'), right: true, cell: (x) => (x.kind === 'loan' && x.interest ? show(x.interest) : '') }, { name: t('Balance on the last day'), right: true, cell: (x) => `${money(x.currency, x.balance)}${x.kind === 'loan' ? ` (${t('Still owed')})` : ''}` }]} />
        </>
      )))}
      {file && <FileBox sub={`${t('For the tax office')}, ${at}`} onClose={() => setFile(false)} make={(password) => mine<StatementFile>('POST', '/year/file', { year: at, password, language: currentLanguage() } satisfies Input['yearFile'])} />}
    </Page>
  );
}
