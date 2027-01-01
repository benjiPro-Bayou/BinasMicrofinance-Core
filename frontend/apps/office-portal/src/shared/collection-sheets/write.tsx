'use client';

import { useState } from 'react';
import { Printer } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { Button, Card, CheckField, Fields, Figures, FindField, Note, PageHead, SelectField, Table, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, payable, plus, typed } from '@binas/staff-web/amounts';
import { clientsOf, findGroups } from '@binas/staff-web/clients/find';
import { came, linesOf, what, whom, type Came, type SheetFull } from '@binas/staff-web/collections/sheet';
import { core } from '@binas/staff-web/core';
import { findStaff, useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { home } from './list';

const right = 'collections.sheet.save';
type Kind = 'group' | 'center' | 'officer';
const kinds: Record<Kind, string> = { group: 'A group', center: 'A center, all its groups', officer: 'Clients of a loan officer' };

/** Chooses from whom and for which day. */
export function NewSheet({ group }: { group?: string }) {
  const known = useLoad('start of a sheet', async (signal) => {
    const [system, [choice]] = await Promise.all([core.GET('/system', { signal }), clientsOf(group ? [group] : [], true)]);
    return system.data ? { data: { today: system.data.business_date, choice } } : system;
  });
  return (
    <>
      <PageHead title="New collection sheet" crumb="Collection sheets" />
      <Loaded from={known}>{({ today, choice }) => <Choose today={today} choice={choice} />}</Loaded>
    </>
  );
}

function Choose({ today, choice }: { today: string; choice?: Choice }) {
  const [kind, setKind] = useState<Kind>('group');
  const [of, setOf] = useState(choice);
  const [day, setDay] = useState(today);
  const [empty, setEmpty] = useState(false);
  const later = day > today;
  return (
    <div className="stack">
      <div className="no-print">
        <Card title="From whom">
          <Fields>
            <SelectField label="Collect from" value={kind} onChange={(e) => { setKind(e.target.value as Kind); setOf(undefined); }} options={Object.entries(kinds).map(([value, name]) => ({ value, name }))} />
            <FindField key={kind} label={kind === 'group' ? 'Group' : kind === 'center' ? 'Center' : 'Loan officer'} required value={of} onChange={setOf} find={kind === 'officer' ? findStaff : findGroups(kind)} />
            <TextField label="Day" type="date" required value={day} onChange={(e) => setDay(e.target.value)} />
          </Fields>
          <CheckField label="Empty sheet to print, for the meeting" checked={empty || later} disabled={later} onChange={(e) => setEmpty(e.target.checked)} />
        </Card>
      </div>
      {of && day && <Start key={`${of.id} ${day}`} from={kind === 'officer' ? { officer: of.id } : { group: of.id }} name={kind === 'officer' ? `Clients of ${of.name}` : of.name} day={day} empty={empty || later} />}
    </div>
  );
}

type From = { group?: string; officer?: string };
type Known = { from: From; day: string; start: Schemas['CollectionStart'] };

function Start({ from, name, day, empty }: { from: From; name: string; day: string; empty: boolean }) {
  const start = useLoad(`start ${JSON.stringify(from)} ${day}`, (signal) => core.GET('/collection-sheets/start', { params: { query: { ...from, day } }, signal }));
  return (
    <Loaded from={start}>{(s) => {
      if (s.clients.length === 0) return <Note>Nobody has to pay something until this day.</Note>;
      return empty ? <Paper name={name} start={s} /> : <Fill from={from} day={day} start={s} />;
    }}</Loaded>
  );
}

/** For the meeting: the officer fills it in by hand. */
function Paper({ name, start }: { name: string; start: Known['start'] }) {
  const lines = linesOf(start.clients);
  const line = <span aria-hidden="true">________</span>;
  return (
    <Card title={`${name}, ${fullDay(start.day)}`} right={<span className="no-print"><Button icon={Printer} onClick={() => window.print()}>Print</Button></span>}>
      <Table label="Empty sheet" rows={lines} rowKey={(l) => l.key} total={['Total', '', `${start.currency} ${amount(dueOf(lines))}`, '', '', '']} columns={[
        { name: 'Client', cell: (l) => whom(l) }, { name: 'For', cell: what }, { name: 'Due', right: true, cell: (l) => l.loan && amount(l.loan.due) },
        { name: 'Paid', right: true, cell: () => line }, { name: 'Came', cell: (l) => l.first && line }, { name: 'Signature', cell: (l) => l.first && line },
      ]} />
    </Card>
  );
}

const dueOf = (lines: ReturnType<typeof linesOf>) => plus('0.00', ...lines.flatMap((l) => (l.loan ? [l.loan.due] : [])));

/** Changes a sheet that no teller took yet. */
export function ChangeSheet({ of, close, done }: { of: SheetFull; close: () => void; done: () => void }) {
  const { group, officer, day, currency } = of.sheet;
  const from = { group: group?.id, officer: officer?.id };
  const start = useLoad(`again ${of.sheet.id}`, (signal) => core.GET('/collection-sheets/start', { params: { query: { ...from, day, currency } }, signal }));
  return <Loaded from={start}>{(s) => <Fill from={from} day={day} start={withOld(s, of)} old={of} close={close} done={done} />}</Loaded>;
}

/** What stood on the sheet stays there, also when nothing is due any more. */
function withOld(start: Known['start'], { clients }: SheetFull): Known['start'] {
  const missing = clients.filter((c) => !start.clients.some((x) => x.client.id === c.client.id));
  return { ...start, clients: [...start.clients, ...missing] };
}

function Fill({ from, day, start, old, close, done }: Known & { old?: SheetFull; close?: () => void; done?: () => void }) {
  const router = useRouter();
  const [id] = useState(() => old?.sheet.id ?? newId());
  const lines = linesOf(start.clients);
  const [paid, setPaid] = useState<Record<string, string>>(() => Object.fromEntries(linesOf(old?.clients ?? []).flatMap((l) => { const sum = l.loan?.paid ?? l.saving?.paid; return sum ? [[l.key, amount(sum)]] : []; })));
  const members = start.clients.filter((c) => c.group);
  // A group with a list keeps it. Most people come, so only the others need a touch.
  const asked = members.filter((c) => !c.came);
  const [answers, setAnswers] = useState<Record<string, Came>>(() => Object.fromEntries(members.map((c) => [c.client.id, old?.clients.find((x) => x.client.id === c.client.id)?.came ?? 'present'])));
  const [note, setNote] = useState(old?.note ?? '');
  const saving = useSaving(right);
  const given = lines.filter((l) => (l.loan || l.saving) && paid[l.key]?.trim() && !isNothing(paid[l.key]!));
  const sum = (list: typeof lines) => plus('0.00', ...list.map((l) => typed(paid[l.key]!)));
  const due = lines.filter((l) => l.loan && !isNothing(l.loan.due));
  return (
    <Form title={old ? 'Change the sheet' : undefined} right={right} atOnce action="Hand over to the teller" saving={saving} fields={['lines.', 'note']} wrong={given.length === 0} onCancel={close} onSave={async () => {
      const body = {
        version: old?.sheet.version ?? 0, group_id: from.group, officer_id: from.officer, day, currency: start.currency, note: note.trim() || undefined,
        lines: given.map((l) => ({ client_id: l.client.client.id, loan_id: l.loan?.id, account_id: l.saving?.id, amount: typed(paid[l.key]!) })),
        came: asked.map((c) => ({ client_id: c.client.id, group_id: c.group!.id, came: answers[c.client.id]! })),
      };
      if (!await saving.save({ id, ...body }, (header) => core.PUT('/collection-sheets/{id}', { params: { path: { id }, header }, body }))) return;
      if (done) done(); else router.push(`${home}/${id}`);
    }}>
      {due.length > 0 && <div className="row"><Button onClick={() => setPaid((now) => ({ ...now, ...Object.fromEntries(due.map((l) => [l.key, payable(l.loan!.due, start.cash_step)])) }))}>Everybody paid what is due</Button>{start.cash_step && <span className="soft">Up to the next {start.currency} {start.cash_step}, because cash has no smaller coin.</span>}</div>}
      <Table label="Who paid what" rows={lines} rowKey={(l) => l.key} total={['Total', '', amount(dueOf(lines)), `${start.currency} ${sum(given)}`, ...(members.length > 0 ? [''] : [])]} columns={[
        { name: 'Client', cell: (l) => whom(l) }, { name: 'For', cell: what }, { name: 'Due', right: true, cell: (l) => l.loan && amount(l.loan.due) },
        { name: 'Paid now', right: true, cell: (l) => {
          const n = given.indexOf(l);
          return (l.loan || l.saving) && <TextField hideLabel label={`Paid by ${l.client.client.name} for ${l.loan?.number ?? l.saving!.number}`} inputMode="decimal" autoComplete="off" value={paid[l.key] ?? ''} onChange={(e) => setPaid({ ...paid, [l.key]: e.target.value })} problem={n < 0 ? undefined : saving.at(`lines.${n}.amount`)} />;
        } },
        ...(members.length > 0 ? [{ name: 'Attendance', cell: (l: typeof lines[number]) => l.first && l.client.group && (l.client.came ? came[l.client.came]
          : <SelectField hideLabel label={`How ${l.client.client.name} came`} value={answers[l.client.client.id]} onChange={(e) => setAnswers({ ...answers, [l.client.client.id]: e.target.value as Came })} options={Object.entries(came).map(([value, name]) => ({ value, name }))} />) }] : []),
      ]} />
      <Figures items={[
        { name: 'Cash to hand over', value: `${start.currency} ${sum(given)}` }, { name: 'For loans', value: sum(given.filter((l) => l.loan)) }, { name: 'Into savings', value: sum(given.filter((l) => l.saving)) },
      ]} />
      <TextArea label="Note" maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} problem={saving.at('note')} />
      <p className="soft">Give the cash to a teller on the same day. The payments count from the day when the teller has counted it.</p>
    </Form>
  );
}
