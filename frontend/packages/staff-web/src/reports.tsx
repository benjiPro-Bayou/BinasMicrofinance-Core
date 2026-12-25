'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useState, type ReactNode } from 'react';
import { Clock, FileSpreadsheet, FileText, Play, Printer } from 'lucide-react';
import { Button, Card, Fields, Figures, FindField, Note, PageHead, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from './core';
import { amount } from './amounts';
import { corrected } from './correcting';
import { findOffices, findStaff, useForm, useLoad, useSaving } from './data';
import { AccountField, useChart, useCurrencies } from './ledger';
import { useMe, useRights } from './me';
import { Form, fullDay, fullTime, Loaded } from './parts';
import { problemOf, type Problem } from './problems';

export type Report = Schemas['Report'];
export type Result = Schemas['ReportResult'];
type Asks = Pick<Report, 'dates' | 'by_currency' | 'by_account' | 'by_staff'>;

export const areas: Record<Report['area'], string> = {
  accounting: 'Accounting', offices: 'Offices and staff', loans: 'Loans', clients: 'Clients', savings: 'Savings', payments: 'Payments', cash: 'Cash', compliance: 'Compliance',
};
export const kinds: Record<Report['kind'], string> = { table: 'Table', chart: 'Chart and table', number: 'One number', letter: 'Letter' };
export const did: Record<Schemas['ReportWhat'], string> = { tried: 'Tried', seen: 'Seen', printed: 'Printed', excel: 'Excel', csv: 'CSV', made: 'Made in the background' };

export const useReports = () => useLoad('reports', (signal) => core.GET('/reports', { signal }));

export type Chosen = { office?: Choice; day: string; from: string; to: string; currency: string; account?: string; staff?: Choice };
/** A report opens with the business date, or with the days of its month so far. */
export const start = (date: string, currency: string): Chosen => ({ day: date, from: `${date.slice(0, 8)}01`, to: date, currency });

/** Only what the report asks for goes along. */
export const choicesOf = (asks: Asks, c: Chosen): Schemas['ReportChoices'] => ({
  office_id: c.office?.id,
  ...(asks.dates === 'day' && { day: c.day || undefined }),
  ...(asks.dates === 'period' && { from: c.from || undefined, to: c.to || undefined }),
  ...(asks.by_currency && { currency: c.currency }),
  ...(asks.by_account && { account_id: c.account }),
  ...(asks.by_staff && { staff_id: c.staff?.id }),
});

export function Choices({ asks, chosen, onChange, problem }: { asks: Asks; chosen: Chosen; onChange: (c: Chosen) => void; problem?: Problem }) {
  const chart = useChart();
  const currencies = useCurrencies();
  const set = (more: Partial<Chosen>) => onChange({ ...chosen, ...more });
  const at = (field: string) => (problem?.field === `choices.${field}` ? problem.text : undefined);
  const names = currencies.items.some((c) => c.code === chosen.currency) ? currencies.items : [{ code: chosen.currency, name: '' }, ...currencies.items];
  return (
    <Fields>
      <FindField label="Office" placeholder="All offices of your role" value={chosen.office} onChange={(office) => set({ office })} find={findOffices} />
      {asks.dates === 'day' && <TextField label="On the day" type="date" required value={chosen.day} onChange={(e) => set({ day: e.target.value })} problem={at('day')} />}
      {asks.dates === 'period' && <TextField label="From" type="date" required value={chosen.from} onChange={(e) => set({ from: e.target.value })} problem={at('from')} />}
      {asks.dates === 'period' && <TextField label="To" type="date" required value={chosen.to} onChange={(e) => set({ to: e.target.value })} problem={at('to')} />}
      {asks.by_account && <AccountField label="Account" required accounts={(chart.data?.items ?? []).filter((a) => !a.header)} value={chosen.account} onChange={(account) => set({ account })} problem={at('account_id')} />}
      {asks.by_staff && <FindField label="Member of staff" required value={chosen.staff} onChange={(staff) => set({ staff })} find={findStaff} problem={at('staff_id')} />}
      {asks.by_currency && <SelectField label="Currency" required value={chosen.currency} onChange={(e) => set({ currency: e.target.value })} options={names.map((c) => ({ value: c.code, name: `${c.code} ${c.name}`.trim() }))} problem={at('currency')} />}
    </Fields>
  );
}

const shown = (type: Schemas['ReportColumn']['type'], value: string | null) => {
  if (value === null) return '';
  if (type === 'number' || type === 'whole') return amount(value);
  return type === 'date' ? fullDay(value) : type === 'time' ? fullTime(value) : type === 'yes_no' ? value === 'yes' ? 'Yes' : 'No' : value;
};
/** A choice in words: an office is only its name, a day has its month. */
export const factOf = (f: Schemas['ReportFact']) => (/^\d{4}-\d\d-\d\d$/.test(f.value) ? `${f.name} ${fullDay(f.value)}` : f.value);

const isNumber = (c: Schemas['ReportColumn']) => c.type === 'number' || c.type === 'whole';

/** The first number of each row as a bar. The table below holds every value. */
function Bars({ of }: { of: Result }) {
  const at = of.columns.findIndex(isNumber);
  const rows = of.rows.slice(0, 40).map((r) => ({ name: shown(of.columns[0]!.type, r[0] ?? null), value: Number(r[at] ?? 0), text: shown(of.columns[at]!.type, r[at] ?? null) }));
  const largest = Math.max(...rows.map((r) => Math.abs(r.value)), 0) || 1;
  return (
    <Card title={of.columns[at]!.name}>
      <ul className="bars">
        {rows.map((r, n) => (
          <li key={n}>
            <span>{r.name}</span>
            <span className="bar-line"><span className="bar" style={{ width: `${Math.abs(r.value) / largest * 100}%` }} /></span>
            <span className="num">{r.text}</span>
          </li>
        ))}
      </ul>
      {of.count > rows.length && <p className="soft">The first {rows.length} of {amount(String(of.count))}. The report holds all.</p>}
    </Card>
  );
}

export function Shown({ of, largeBelow }: { of: Result; largeBelow?: boolean }) {
  const [first, ...others] = of.facts;
  const letter = of.letter;
  const rows = of.rows.map((r, n) => ({ r, n }));
  const chart = of.kind === 'chart' && of.rows.length > 0 && of.columns.some(isNumber) && !isNumber(of.columns[0]!);
  const figure = of.kind === 'number' ? of.columns.findIndex(isNumber) : -1;
  return (
    <div className="stack" aria-live="polite">
      <p className="report-facts">
        <strong>{[first?.value, ...others.map((f) => `${f.name} ${/^\d{4}-\d\d-\d\d$/.test(f.value) ? fullDay(f.value) : f.value}`)].join(', ')}.</strong>{' '}
        Made {fullTime(of.made_at)} by {of.made_by}, number RP-{of.number}.{of.open_day && ' The last day is still open, so its figures can change.'}
      </p>
      {of.more && <Note tone="wait">There are more than 20,000 rows, so there is no total and no file at once. Choose fewer days or one office{largeBelow ? ', or ask for the large file below' : ''}.</Note>}
      {figure >= 0 && of.rows[0] && <Figures items={[{ name: of.columns[figure]!.name, value: shown(of.columns[figure]!.type, of.rows[0][figure] ?? null) }]} />}
      {chart && <Bars of={of} />}
      {letter !== undefined && of.rows.length === 0 && <Note>Nothing fits, so there is no letter.</Note>}
      {letter !== undefined && of.rows.map((r, n) => (
        <article key={n} className="letter">{letter.replace(/\{([^{}\n]+)\}/g, (_, name: string) => { const at = of.columns.findIndex((c) => c.name === name); return shown(of.columns[at]!.type, r[at] ?? null); })}</article>
      ))}
      {letter === undefined && figure < 0 && (
        <Table label={of.name} rows={rows} rowKey={(row) => String(row.n)} empty="Nothing fits these choices."
          columns={of.columns.map((c, at) => ({ name: c.name, right: isNumber(c), cell: (row: (typeof rows)[number]) => shown(c.type, row.r[at] ?? null) }))}
          total={of.totals?.some((t) => t !== null) ? of.columns.map((c, at) => (at === 0 && of.totals![0] === null ? 'Total' : shown(c.type, of.totals![at] ?? null))) : undefined} />
      )}
      {letter === undefined && of.rows.length < of.count && <p className="soft">The first {amount(String(of.rows.length))} of {of.more ? 'more than ' : ''}{amount(String(of.count))} rows. The total is of all of them. Take the file to read every row.</p>}
    </div>
  );
}

/** The browser saves the file from memory. */
export const keep = (file: Pick<Schemas['ReportFile'], 'content' | 'type' | 'name'>) =>
  keepBlob(new Blob([Uint8Array.from(atob(file.content), (c) => c.charCodeAt(0))], { type: file.type }), file.name);

export function keepBlob(content: Blob, name: string) {
  const address = URL.createObjectURL(content);
  const link = document.createElement('a');
  link.href = address;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(address), 10_000);
}

/** One report: its choices, what it gives, and the ways out of the system. */
export function OneReport({ report, date, currency }: { report: Report; date: string; currency: string }) {
  const [chosen, setChosen] = useState(() => ({ ...start(date, currency), ...sentChoices() }));
  const [waits, setWaits] = useState('');
  const { me } = useMe();
  const [result, setResult] = useState<{ of: Result; asked: string }>();
  const [busy, setBusy] = useState('');
  const [problem, setProblem] = useState<Problem>();
  const { sees, makes } = useRights();
  const place = usePlace();
  const choices = choicesOf(report, chosen);
  const asked = JSON.stringify(choices);
  const path = { id: report.id };

  const go = async <T,>(what: string, ask: () => Promise<{ data?: T; error?: unknown }>) => {
    setBusy(what);
    setProblem(undefined);
    let got: { data?: T; error?: unknown };
    try { got = await ask(); } catch { got = { error: {} }; }
    setBusy('');
    if (got.error !== undefined) setProblem(problemOf(got.error));
    return got.data;
  };
  const run = async (print?: true) => {
    if (!print) setResult(undefined);
    const of = await go(print ? 'print' : 'run', () => core.POST('/reports/{id}/run', { params: { path }, body: { choices, print } }));
    if (!of) return;
    setResult({ of, asked });
    // The page must show the new numbers before the browser takes its picture.
    if (print) setTimeout(() => window.print(), 100);
  };
  const file = async (form: 'excel' | 'csv') => {
    const got = await go(form, () => core.POST('/reports/{id}/file', { params: { path }, body: { choices, form } }));
    if (got) keep(got);
  };
  const later = async () => {
    const got = await go('later', () => core.POST('/reports/{id}/kept', { params: { path }, body: { choices, form: me?.exports ? 'excel' : 'screen' } }));
    if (got) setWaits(asked);
  };
  if (report.by_account && !sees('ledger.account.view')) return <Note>This report asks for a ledger account, and your role does not see the chart of accounts.</Note>;
  if (report.by_staff && !sees('organisation.employee.view')) return <Note>This report is about one member of staff, and your role does not see the staff.</Note>;
  const fresh = result?.asked === asked;
  const large = !!me?.exports && makes('reports.large.ask') && ((fresh && result.of.more) || problem?.code === 'report_too_large' || !!corrected(askLarge));
  return (
    <div className="stack">
      <div className="no-print stack">
        {report.description && <p className="soft">{report.description}</p>}
        <form noValidate className="stack" onSubmit={(e) => { e.preventDefault(); if (!busy) void run(); }}>
          <Card><Choices asks={report} chosen={chosen} onChange={setChosen} problem={problem} /></Card>
          <div className="row">
            <Button look="main" type="submit" icon={Play} disabled={!!busy}>{busy === 'run' ? 'Working it out' : 'Run report'}</Button>
            <Button icon={Clock} disabled={!!busy || waits === asked} onClick={() => void later()}>Make it in the background</Button>
            {fresh && result.of.may_export && result.of.rows.length > 0 && !result.of.more && (
              <>
                <Button icon={FileSpreadsheet} disabled={!!busy} onClick={() => void file('excel')}>Excel</Button>
                <Button icon={FileText} disabled={!!busy} onClick={() => void file('csv')}>CSV</Button>
                <Button icon={Printer} disabled={!!busy} onClick={() => void run(true)}>Print or PDF</Button>
              </>
            )}
          </div>
        </form>
        {problem && !problem.field?.startsWith('choices.') && <Note tone="bad">{problem.text}</Note>}
        {waits === asked && <Note tone="good">This report is made in the background. A message tells you when it is ready. You find it under <Link href={`${place}?tab=kept`}>Reports, Made for me</Link>.</Note>}
        {large && <LargeFile report={report.id} choices={choices} />}
        {result && !fresh && <Note>The choices changed. Run the report again.</Note>}
      </div>
      {result && fresh && <Shown of={result.of} largeBelow={large} />}
    </div>
  );
}

const askLarge = 'reports.large.ask';

/** What stood in a request that was sent back. An office is chosen again, because only its key was sent. */
function sentChoices(): Partial<Chosen> {
  const sent = corrected(askLarge)?.content.choices as Schemas['ReportChoices'] | undefined;
  if (!sent) return {};
  const { day, from, to, currency, account_id: account } = sent;
  return Object.fromEntries(Object.entries({ day, from, to, currency, account }).filter(([, v]) => v !== undefined));
}

/** The page with the reports of this person, in the work where they are now. */
export function usePlace() {
  const first = usePathname().split('/')[1];
  return first === 'supervisor' || first === 'branch-manager' ? `/${first}/reports` : '/back-office/reports';
}

function LargeFile({ report, choices }: { report: string; choices: Schemas['ReportChoices'] }) {
  const { f, set } = useForm({ form: 'excel' as 'excel' | 'csv' }, askLarge);
  const saving = useSaving(askLarge);
  return (
    <Form right={askLarge} title="Take the large file" action="Ask a second person" saving={saving} fields={['form']} onSave={() => {
      void saving.save({ report, choices, ...f }, (header) => core.POST('/reports/{id}/large-file', { params: { path: { id: report }, header }, body: { choices, ...f } }));
    }}>
      <p className="soft">A file with more than 20,000 rows leaves the system only when a second person agrees. It has at most 200,000 rows, is made in the background and then lies under Made for me.</p>
      <Fields><SelectField label="File" value={f.form} onChange={(e) => set('form', e.target.value as 'excel' | 'csv')} options={[{ value: 'excel', name: 'Excel' }, { value: 'csv', name: 'CSV' }]} /></Fields>
    </Form>
  );
}

/** A page that shows the report with this name. */
export function ReportPage({ name, crumb }: { name: string; crumb: string }) {
  const reports = useReports();
  return (
    <>
      <PageHead title={name} crumb={crumb} />
      <Loaded from={reports}>{(list) => {
        const report = list.items.find((r) => r.name.toLowerCase() === name.toLowerCase());
        return report ? <OneReport report={report} date={list.business_date} currency={list.base_currency} /> : <Note>No report of your role has the name {name}. An administrator can add it under Administration, Reports.</Note>;
      }}</Loaded>
    </>
  );
}

export function ReportList({ list, href }: { list: Report[]; href: (r: Report) => string }) {
  const groups = Object.entries(areas).map(([area, name]) => ({ name, of: list.filter((r) => r.area === area) })).filter((g) => g.of.length > 0);
  return (
    <>
      {groups.length === 0 && <Note>There is no report for your role yet.</Note>}
      {groups.map((g) => (
        <Card key={g.name} title={g.name}>
          <ul className="report-list">
            {g.of.map((r) => <li key={r.id}><Link href={href(r)}>{r.name}</Link><span className="soft">{r.description}</span></li>)}
          </ul>
        </Card>
      ))}
      <Note>You see only the reports and the offices of your role. Every report that is opened, printed or exported is written down with your name, the choices and the time.</Note>
    </>
  );
}

/** A first page: its own content, and the reports that stand on it, already worked out. */
export function Dashboard({ title, fits, actions, children }: { title: string; fits: (r: Report) => boolean; actions?: ReactNode; children?: ReactNode }) {
  const { sees } = useRights();
  return (
    <>
      <PageHead title={title}>{actions}</PageHead>
      {children}
      {sees('reports.report.view') ? <ReportTiles fits={fits} /> : !children && <Note>Your role does not open reports, so nothing stands here. Choose your work in the menu.</Note>}
    </>
  );
}

/** Only for those who may open reports. */
export function ReportTiles({ fits }: { fits: (r: Report) => boolean }) {
  const reports = useReports();
  return (
    <Loaded from={reports}>{(list) => {
      const tiles = list.items.filter((r) => r.on_home && !r.by_account && !r.by_staff && fits(r));
      return tiles.length === 0 ? <Note>Nothing stands on this page for your role yet. An administrator chooses it for each report.</Note>
        : <div className="dashboard">{tiles.map((r) => <Tile key={r.id} report={r} choices={choicesOf(r, start(list.business_date, list.base_currency))} />)}</div>;
    }}</Loaded>
  );
}

function Tile({ report, choices }: { report: Report; choices: Schemas['ReportChoices'] }) {
  const got = useLoad(report.id, (signal) => core.POST('/reports/{id}/run', { params: { path: { id: report.id } }, body: { choices }, signal }));
  const box = (children: ReactNode) => <Card title={report.name}>{children}</Card>;
  if (got.problem) return box(<Note tone="wait">{got.problem.text}</Note>);
  if (!got.data) return box(<><span className="loading-line" /><span className="loading-line" /></>);
  const of = got.data;
  const days = [choices.from ?? choices.day, choices.to].filter((d) => d !== undefined).map(fullDay).join(' to ');
  const at = of.columns.findIndex(isNumber);
  if (of.rows.length === 0) return box(<p className="soft">Nothing yet.</p>);
  if (of.kind === 'number' && at >= 0) return box(<><strong className="figure num">{shown(of.columns[at]!.type, of.rows[0]![at] ?? null)}</strong><span className="soft">{days || report.description}</span></>);
  if (of.kind === 'chart' && at > 0) return <Bars of={{ ...of, rows: of.rows.slice(0, 12), columns: of.columns.map((c, n) => (n === at ? { ...c, name: report.name } : c)) }} />;
  return box(<Shown of={{ ...of, rows: of.rows.slice(0, 8) }} />);
}
