'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Send as SendIcon } from 'lucide-react';
import { Button, ButtonLink, Card, CheckField, Chip, Details, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { doneNow, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { RemittanceList } from '@binas/staff-web/remittances/list';
import { progress, type Remittance } from '@binas/staff-web/remittances/words';
import { useMyDrawer } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Waiting } from '../../../shared/counter/after';
import { remittancePage, remittanceOf } from '../../../shared/counter/data';

const right = 'remittances.payout.make';

/** The receiver says the reference and shows an ID paper. The page never shows the whole name, so the teller has to read it from the paper. */
export function PayOut() {
  const mine = useMyDrawer();
  const { makes } = useRights();
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title="Remittance">{makes('remittances.sending.make') && <ButtonLink icon={SendIcon} href="/teller/remittance/send">Send money</ButtonLink>}</PageHead>
      <WithDrawer from={mine}>{(turn) => (
        <>
          <Find key={round} office={turn.office.id} next={() => setRound((n) => n + 1)} />
          <h2>Sent and paid here</h2>
          <RemittanceList page={remittancePage} office={turn.office.id} />
        </>
      )}</WithDrawer>
    </>
  );
}

function Find({ office, next }: { office: string; next: () => void }) {
  const [text, setText] = useState(() => (corrected(right)?.content.reference as string | undefined) ?? '');
  const [found, setFound] = useState<{ reference: string; item?: Remittance }>();
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  return (
    <>
      <form noValidate onSubmit={async (e) => {
        e.preventDefault();
        const reference = text.trim();
        if (busy || reference.length < 4) return setProblem('Write the whole reference.');
        setBusy(true);
        setProblem(undefined);
        const { data, error } = await core.POST('/remittances/finding', { body: { reference } }).catch(() => ({ data: undefined, error: {} }));
        setBusy(false);
        if (data) setFound({ reference, item: data.item });
        else setProblem(problemOf(error).text);
      }}>
        <Card title="Pay a remittance">
          <Fields><TextField label="Reference number" required inputMode="numeric" autoComplete="off" maxLength={40} value={text} onChange={(e) => { setText(e.target.value); setFound(undefined); }} problem={problem} hint="All 12 digits, from the receiver" /></Fields>
          <div className="row"><Button look={found?.item ? undefined : 'main'} type="submit" disabled={busy}>Find it</Button></div>
        </Card>
      </form>
      {found && (found.item ? <Found key={found.item.id} of={found.item} reference={found.reference} office={office} next={next} /> : <Note tone="bad">There is no money with this reference. Ask the receiver to read it again.</Note>)}
    </>
  );
}

function Found({ of: r, reference, office, next }: { of: Remittance; reference: string; office: string; next: () => void }) {
  const [state, tone] = progress(r);
  return (
    <>
      <Card title={money(r)} right={<Chip tone={tone}>{state}</Chip>}>
        <Details items={[['Receiver', r.receiver], ['From', r.sender.name], ['Sent at', r.office.name], ['Sent on', fullDay(r.day)], ['Until', fullDay(r.last_day)]]} />
      </Card>
      {r.state === 'paid' && <Note tone="bad">This money was paid already{r.end && ` on ${fullDay(r.end.day)} at ${r.end.office.name}`}.</Note>}
      {r.state === 'returned' && <Note tone="bad">The sender got this money back.</Note>}
      {r.state === 'ready' && (r.held ? <Note tone="wait">Head office looks at this one first. Ask the receiver to come back later.</Note>
        : r.over ? <Note tone="bad">The time to fetch it is over. Only the sender gets the money now.</Note>
          : r.waits ? <Note tone="wait"><SentForApproval of={r.waits} /></Note>
            : <Fill of={r} reference={reference} office={office} next={next} />)}
    </>
  );
}

function Fill({ of: r, reference, office, next }: { of: Remittance; reference: string; office: string; next: () => void }) {
  const router = useRouter();
  const form = useLoad(`id types ${office}`, (signal) => core.GET('/client-form', { params: { query: { office } }, signal }));
  const { f, set } = useForm({ name: '', id_type: '', id_number: '', note: '' }, right);
  const [seen, setSeen] = useState(false);
  const saving = useSaving();
  const { at } = saving;
  if (saving.sent) return <Waiting sent={saving.sent} way="out" back={saving.back} next={next} find={remittanceOf} page={remittancePage} />;
  return (
    <Loaded from={form}>{({ id_types }) => {
      const types = id_types.filter((t) => t.needed_for !== 'companies').map((t) => t.name);
      const type = f.id_type || types[0] || '';
      return (
        <Form title="Who fetches it" right={right} saving={saving} fields={['name', 'id_type', 'id_number', 'seen', 'note']} onSave={async () => {
          const body: Schemas['RemittancePayout'] = { reference, name: f.name.trim(), id_type: type, id_number: f.id_number.trim(), seen, note: f.note.trim() || undefined };
          for (const field of ['name', 'id_type', 'id_number'] as const) if (!body[field]) return saving.miss(field);
          let done: Schemas['RemittanceDone'] | undefined;
          if (await saving.save(body, async (header) => { const got = await core.POST('/remittances/{id}/payout', { params: { path: { id: r.id }, header }, body }); done = doneNow(got); return got; }) && done) router.push(remittancePage(r.id));
        }}>
          <Fields>
            <TextField label="Name on the ID paper" required maxLength={200} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} hint="All names, as they stand there" />
            {types.length > 0 ? <SelectField label="ID paper" value={type} onChange={(e) => set('id_type', e.target.value)} problem={at('id_type')} options={types.map((name) => ({ value: name, name }))} />
              : <TextField label="ID paper" required maxLength={60} value={f.id_type} onChange={(e) => set('id_type', e.target.value)} problem={at('id_type')} />}
            <TextField label="Number of the ID paper" required maxLength={60} autoComplete="off" value={f.id_number} onChange={(e) => set('id_number', e.target.value)} problem={at('id_number')} />
            <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
          </Fields>
          <CheckField label="I compared the person with the photo on the ID paper" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
          {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
        </Form>
      );
    }}</Loaded>
  );
}
