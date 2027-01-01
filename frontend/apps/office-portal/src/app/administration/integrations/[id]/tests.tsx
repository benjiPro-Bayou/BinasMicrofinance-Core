'use client';

import { useState } from 'react';
import { Button, Chip, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime } from '@binas/staff-web/parts';
import { why } from '@binas/staff-web/outside/words';
import { problemOf } from '@binas/staff-web/problems';
import type { Settings } from '../words';

type Test = Schemas['PartnerTest'];
/** They need no number of an account. */
const noNumber = (kind: Test['kind']) => kind === 'received' || kind === 'returned';
const kinds: Record<Test['kind'], [name: string, number: string, played: string]> = {
  name_check: ['Name of a receiver', 'A number that the partner knows', '10001234567891'], accepted: ['A payment that is paid', 'A number that takes money', '10001234567891'],
  refused: ['A payment that is refused', 'A number that the partner refuses', '10001234567897'], no_answer: ['A payment without an answer', 'A number for which the partner stays silent', '10001234567899'],
  received: ['A payment that the partner sends to us', 'Any number', '1'],
  returned: ['Such a payment that we send back', 'Any number', '1'],
};

/** Every test that must pass before real money goes this way. Settings that are not sent yet can be tried too. */
export function Tests({ id, tests, settings, ran }: { id: string; tests: Test[]; settings: Settings; ran?: () => void }) {
  const { makes, sees } = useRights();
  const may = makes('partners.test.run') || sees('partners.test.run');
  const played = settings.connection.type === 'simulator';
  const [numbers, setNumbers] = useState<Partial<Record<Test['kind'], string>>>({});
  const [bank, setBank] = useState('');
  const [busy, setBusy] = useState<Test['kind']>();
  const [done, setDone] = useState<Partial<Record<Test['kind'], Test>>>({});
  const [problem, setProblem] = useState<string>();
  const banks = useLoad(`banks for tests ${sees('partners.bank.view')}`, async (signal) => (sees('partners.bank.view') ? core.GET('/banks', { signal }) : { data: { items: [] } }));
  const numberOf = (kind: Test['kind']) => numbers[kind] ?? (played || noNumber(kind) ? kinds[kind][2] : '');
  async function run(kind: Test['kind']) {
    setBusy(kind);
    setProblem(undefined);
    let answer: { data?: Test; error?: unknown };
    try { answer = await core.POST('/partners/{id}/tests', { params: { path: { id } }, body: { kind, number: numberOf(kind).trim(), bank: bank || undefined, settings: ran ? undefined : settings } }); } catch { answer = { error: {} }; }
    setBusy(undefined);
    if (!answer.data) return setProblem(problemOf(answer.error).text);
    setDone((now) => ({ ...now, [kind]: answer.data }));
    ran?.();
  }
  const rows = tests.map((t) => done[t.kind] ?? t);
  return (
    <div className="stack">
      <Note>{played ? 'We play this partner ourselves, so these tests only show that our side works. ' : 'The tests go to the test address of the partner. '}No money moves. {!played && tests.some((t) => t.kind === 'received') && 'The payment that comes to us is sent by the partner, to our test address. '}A new connection or new services take real payments only when every test here has passed.</Note>
      {banks.data && banks.data.items.length > 0 && <Fields><SelectField label="Bank of the test accounts" value={bank} onChange={(e) => setBank(e.target.value)} options={[{ value: '', name: 'Not needed' }, ...banks.data.items.map((b) => ({ value: b.code, name: b.name }))]} /></Fields>}
      <Table label="Tests" rows={rows} rowKey={(t) => t.kind} empty="Switch on a service that sends or receives money first." columns={[
        { name: 'Test', cell: (t) => kinds[t.kind][0] },
        { name: 'Number', cell: (t) => noNumber(t.kind) ? 'Not needed' : <TextField hideLabel label={`Number for: ${kinds[t.kind][0]}`} placeholder={kinds[t.kind][1]} maxLength={40} autoComplete="off" value={numberOf(t.kind)} onChange={(e) => setNumbers({ ...numbers, [t.kind]: e.target.value })} /> },
        { name: 'Result', cell: (t) => <span aria-live="polite">{t.ran_at ? <><Chip tone={t.ok ? 'good' : 'bad'}>{t.ok ? 'Passed' : 'Failed'}</Chip>{t.what && <small> {t.what.split(', ').map(why).join(', ')}</small>}</> : <Chip tone="wait">Not run</Chip>}</span> },
        { name: 'Last run', cell: (t) => (t.ran_at ? fullTime(t.ran_at) : 'Never') },
        { name: '', cell: (t) => may && (t.kind !== 'received' || played) && <Button aria-label={`Run: ${kinds[t.kind][0]}`} disabled={!!busy || !numberOf(t.kind).trim()} onClick={() => run(t.kind)}>{busy === t.kind ? 'Running' : 'Run'}</Button> },
      ]} />
      {problem && <Note tone="bad">{problem}</Note>}
    </div>
  );
}

/** The tests that settings in a form need, as the core asks for them. */
export function testsOf(s: Settings): Test[] {
  const on = (names: string[]) => s.services.some((x) => x.on && names.includes(x.service));
  return [...(on(['name_check']) ? ['name_check' as const] : []), ...(on(['send', 'bill', 'qr']) ? ['accepted', 'refused', 'no_answer'] as const : []), ...(on(['receive']) ? ['received' as const] : []), ...(on(['reverse']) ? ['returned' as const] : [])].map((kind) => ({ kind, ok: false }));
}
