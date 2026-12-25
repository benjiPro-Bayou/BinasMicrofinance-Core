'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useState } from 'react';
import { Button, CheckField, Details, Fields, Figures, Note, PageHead, SelectField, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { clientsOf, findClients, officeOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findOffices, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Several, useClientLevels } from '@binas/staff-web/limits/forms';
import { filled, fromField, languageName, levels, options, placesOf, reasons, toField, whos } from '@binas/staff-web/limits/words';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { ClientCan, useBlockRules } from '../parts';

type Input = Schemas['ClientBlockInput'];
type Out = Choice & { reason: string };
const home = '/administration/client-blocks';
const right = 'limits.block.save';

/** The step of a field that the core refuses. */
const parts = ['where', 'what', 'time', 'check'] as const;
type Part = (typeof parts)[number];
function partOf(field = ''): Part {
  if (/^(offices|who|product_id|client_level|left_out)/.test(field)) return 'where';
  if (/^(starts_at|ends_at|note|reason)/.test(field)) return 'time';
  return 'check';
}

export function NewBlock() {
  const sent = corrected(right)?.content as Partial<Input> | undefined;
  const rules = useBlockRules();
  const names = useLoad('names of the block', async () => {
    const [offices, clients] = await Promise.all([Promise.all((sent?.offices ?? []).map(officeOf)), clientsOf(sent?.left_out?.map((x) => x.client_id))]);
    return { data: { offices: offices.filter((o) => o !== undefined), out: clients.map((c) => ({ ...c, reason: sent!.left_out!.find((x) => x.client_id === c.id)!.reason })) } };
  });
  return (
    <>
      <PageHead title="New block" crumb={<Link href={home}>Client blocks</Link>} />
      <Loaded from={rules}>{(r) => <Loaded from={names}>{(n) => <Steps rules={r} first={n} sent={sent} />}</Loaded>}</Loaded>
    </>
  );
}

/** Products with accounts or loans that a block can be about. */
function useProducts(needed: boolean) {
  const { data } = useLoad(`products of a block ${needed}`, async (signal) => {
    if (!needed) return { data: [] };
    const all = await Promise.all((['loan', 'savings', 'fixed_deposit', 'recurring_deposit'] as const).map((kind) => core.GET('/products/{kind}', { params: { path: { kind } }, signal })));
    return { data: all.flatMap((a) => a.data?.items ?? []), error: all.find((a) => a.error)?.error };
  });
  return data ?? [];
}

function Steps({ rules, first, sent }: { rules: Schemas['BlockRules']; first: { offices: Choice[]; out: Out[] }; sent?: Partial<Input> }) {
  const router = useRouter();
  const { sees, makes } = useRights();
  const [id] = useState(newId);
  const [part, setPart] = useState<Part>('where');
  const [offices, setOffices] = useState(first.offices);
  const [out, setOut] = useState(first.out);
  const { f, set } = useForm({
    who: 'all' as Input['who'], product_id: '', client_level: 1, level: rules.level, reason: 'security' as Input['reason'], note: '', starts_now: true, pause_penalties: true, tell: true,
    texts: [] as Schemas['BlockText'][],
  }, right);
  const [starts, setStarts] = useState(toField(sent?.starts_at));
  const [ends, setEnds] = useState(toField(sent?.ends_at));
  const [urgent, setUrgent] = useState(false);
  const products = useProducts(f.who === 'product');
  const names = useClientLevels();
  const saving = useSaving();
  const body = useMemo<Input>(() => ({
    offices: offices.map((o) => o.id), who: f.who, product_id: f.who === 'product' ? f.product_id || undefined : undefined, client_level: f.who === 'level' ? Number(f.client_level) : undefined, level: f.level, reason: f.reason,
    note: f.note.trim() || undefined, starts_now: urgent || f.starts_now, starts_at: urgent || f.starts_now ? undefined : fromField(starts), ends_at: fromField(ends) ?? '', pause_penalties: f.pause_penalties,
    left_out: out.map((c) => ({ client_id: c.id, reason: c.reason })), texts: f.texts, tell: f.tell,
  }), [offices, out, f, starts, ends, urgent]);
  // Whether clients get the text changes nothing that is counted.
  const keyOf = (b: Input) => JSON.stringify({ ...b, tell: true });
  const restOf = (b: Input) => keyOf({ ...b, texts: [] });
  const [checked, setChecked] = useState<{ of: string; rest: string; data?: Schemas['ClientBlockChecked']; problem?: Problem }>();
  const now = checked?.of === keyOf(body) ? checked : undefined;
  const problem = saving.problem ?? now?.problem;
  const at = (field: string) => (problem?.field === field ? problem.text : undefined);

  const check = async (texts = f.texts) => {
    const next = { ...body, texts };
    const [of, rest] = [keyOf(next), restOf(next)];
    setPart('check');
    // An empty day would not even be read by the core.
    if (!body.ends_at) { setChecked({ of, rest, problem: { ...problemOf({ code: 'field_missing' }), field: 'ends_at' } }); setPart('time'); return false; }
    let got: { data?: Schemas['ClientBlockChecked']; error?: unknown };
    try { got = await core.POST('/client-blocks/check', { body: next }); } catch { got = { error: {} }; }
    const wrong = got.error === undefined ? undefined : problemOf(got.error);
    // A wrong text is corrected next to the figures of before.
    setChecked((old) => ({ of, rest, data: got.data ?? (wrong?.field?.startsWith('texts.') ? old?.data : undefined), problem: wrong }));
    if (wrong?.field) setPart(partOf(wrong.field));
    return !wrong;
  };
  // While the core looks at new texts, the figures stay.
  const shown = checked?.rest === restOf(body) ? checked.data : undefined;
  const titles = ['Where and who', 'What is stopped', 'Reason and time', 'Check'];
  const step = parts.indexOf(part);
  const go = (to: Part) => (to === 'check' ? void check() : setPart(to));
  // One person at head office may start it. The second one confirms it afterwards.
  const mayStart = rules.urgent && makes('limits.block.start');
  const action = urgent ? 'limits.block.start' : right;
  return (
    <>
      {!saving.sent && (
        <ol className="steps" aria-label="Steps">
          {parts.map((p, n) => <li key={p}><button type="button" aria-current={n === step ? 'step' : undefined} onClick={() => go(p)}><b>{n + 1}</b>{titles[n]}</button></li>)}
        </ol>
      )}
      <Form title={titles[step]} right={action} atOnce={urgent} action={urgent ? 'Start the block now' : undefined} saving={saving} hideSend={part !== 'check'} wrong={!now?.data || !!now.problem} fields={problem?.field && partOf(problem.field) === part ? [problem.field] : []}
        onCancel={() => router.push(home)} onSave={async () => {
          let refused: Problem | undefined;
          const saved = await saving.save({ id, urgent, ...body }, async (header) => {
            const of = { params: { path: { id }, header }, body };
            const a = await (urgent ? core.PUT('/client-blocks/{id}/urgent', of) : core.PUT('/client-blocks/{id}', of));
            if (a.error) refused = problemOf(a.error);
            return a;
          });
          if (refused?.field) setPart(partOf(refused.field));
          if (saved) router.push(`${home}/${id}`);
        }}>
        {part === 'where' && (
          <>
            <Several label="Offices" value={offices} onChange={setOffices} find={findOffices} problem={at('offices')} hint="A district stands for all branches below it" />
            <Fields>
              <SelectField label="Who" required value={f.who} onChange={(e) => set('who', e.target.value as typeof f.who)} options={options(whos).filter((o) => (o.value !== 'product' || sees('products.product.view')) && (o.value !== 'level' || names.length > 0))} hint="New clients of these branches too" />
              {f.who === 'product' && <SelectField label="Product" required value={f.product_id} onChange={(e) => set('product_id', e.target.value)} problem={at('product_id')} options={[{ value: '', name: 'Choose' }, ...products.map((p) => ({ value: p.id, name: p.name }))]} />}
              {f.who === 'level' && <SelectField label="Level" required value={String(f.client_level)} onChange={(e) => set('client_level', Number(e.target.value))} problem={at('client_level')} options={names.map((name, n) => ({ value: String(n + 1), name }))} />}
            </Fields>
            <Several label="Leave out by name" value={out} find={findClients()} problem={at('left_out')} hint="Such as a health center or the water service" onChange={(all) => setOut(all.map((c) => ({ reason: '', ...c })))}
              more={(c, n) => <TextField label={`Why ${c.name} is left out`} required maxLength={200} value={out[n]?.reason ?? ''} onChange={(e) => setOut(out.map((x, i) => (i === n ? { ...x, reason: e.target.value } : x)))} problem={at(`left_out.${n}.reason`) ?? at(`left_out.${n}.client_id`)} />} />
          </>
        )}
        {part === 'what' && (
          <>
            <Fields><SelectField label="Block" required value={f.level} onChange={(e) => set('level', e.target.value as typeof f.level)} options={options(levels)} /></Fields>
            <ClientCan level={f.level} />
            <CheckField label="No penalties for late payments while it lasts" checked={f.pause_penalties} onChange={(e) => set('pause_penalties', e.target.checked)} />
          </>
        )}
        {part === 'time' && (
          <>
            <Fields>
              <SelectField label="Reason" required value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={options(reasons)} />
              <TextField label="Why" maxLength={500} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} hint="Only staff read it" />
            </Fields>
            {mayStart && <CheckField label={`Urgent: start it now. A second person confirms it within ${rules.urgent_hours} hours, or it ends`} checked={urgent} onChange={(e) => setUrgent(e.target.checked)} />}
            {!urgent && <CheckField label="Starts right after the approval" checked={f.starts_now} onChange={(e) => set('starts_now', e.target.checked)} />}
            <Fields>
              {!urgent && !f.starts_now && <TextField label="Starts" required type="datetime-local" value={starts} onChange={(e) => setStarts(e.target.value)} problem={at('starts_at')} />}
              <TextField label="Ends" required type="datetime-local" value={ends} onChange={(e) => setEnds(e.target.value)} problem={at('ends_at')} hint={`At most ${rules.most_days} days. It ends by itself`} />
            </Fields>
          </>
        )}
        {part === 'check' && (shown ? <Result of={shown} body={body} offices={offices} texts={f.texts} setTexts={(t) => { set('texts', t); return check(t); }} tell={f.tell} setTell={(v) => set('tell', v)} problem={problem} />
          : now?.problem ? null : <Note>{checked && !saving.problem ? 'Something changed. Check it once more.' : 'Counting.'}</Note>)}
        {part === 'check' && now?.problem && <Note tone="bad">{now.problem.text}</Note>}
        <div className="row">
          <Button disabled={step === 0} onClick={() => setPart(parts[step - 1]!)}>Back</Button>
          {part !== 'check' ? <Button look="main" onClick={() => go(parts[step + 1]!)}>Next: {titles[step + 1]}</Button> : !now?.data && <Button onClick={() => void check()}>Check again</Button>}
        </div>
      </Form>
    </>
  );
}

function Result({ of, body, offices, texts, setTexts, tell, setTell, problem }: {
  of: Schemas['ClientBlockChecked']; body: Input; offices: Choice[]; texts: Schemas['BlockText'][]; setTexts: (texts: Schemas['BlockText'][]) => Promise<boolean>; tell: boolean; setTell: (tell: boolean) => void; problem?: Problem;
}) {
  // The usual texts come from the core. Only one that somebody changes here is sent.
  const [open, setOpen] = useState(false);
  const [mine, setMine] = useState(of.texts);
  return (
    <>
      <Figures items={[
        { name: 'Branches', value: String(of.branches), note: placesOf(offices) }, { name: 'Clients', value: String(of.clients), note: body.left_out.length ? `${body.left_out.length} left out` : undefined },
        { name: 'Standing instructions', value: String(of.standing), note: 'Will not run' },
      ]} />
      <Details items={[['Block', levels[body.level]], ['Reason', reasons[body.reason]], ['From', body.starts_now ? 'Right after the approval' : fullTime(body.starts_at!)], ['Until', fullTime(body.ends_at)]]} />
      <h3>What clients read</h3>
      {!open ? (
        <>
          <Details items={of.texts.map((t) => [languageName(t.language), filled(t.text, fullTime(body.ends_at))])} />
          <div className="row"><Button onClick={() => { setMine(of.texts); setOpen(true); }}>Change the texts</Button></div>
        </>
      ) : (
        <>
          <Note tone="wait">Do not write the reason for staff here. [until] stands for the end, [phone] for the help number.</Note>
          {mine.map((t, n) => {
            const at = texts.findIndex((x) => x.language === t.language);
            return <TextArea key={t.language} label={`Text, ${languageName(t.language)}`} maxLength={300} value={t.text} onChange={(e) => setMine(mine.map((x, i) => (i === n ? { ...x, text: e.target.value } : x)))} problem={problem?.field === `texts.${at}.text` ? problem.text : undefined} />;
          })}
          <div className="row"><Button onClick={() => { void setTexts(mine.filter((t) => texts.some((x) => x.language === t.language) || of.texts.find((x) => x.language === t.language)?.text !== t.text)).then((good) => { if (good) setOpen(false); }); }}>Use these texts</Button></div>
        </>
      )}
      <CheckField label="Send this text to the clients" checked={tell} onChange={(e) => setTell(e.target.checked)} />
    </>
  );
}
