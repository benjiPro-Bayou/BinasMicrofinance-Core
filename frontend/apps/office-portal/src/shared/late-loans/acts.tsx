'use client';

import { useState } from 'react';
import { Card, CheckField, Fields, Note, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { languageName } from '@binas/staff-web/limits/words';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { decisions, hows, letters, options, reasons, spoke, ways, type Known } from './words';

/** A call or a visit. It counts at once, and a second person looks at it afterwards. */
export function Contact({ a, done }: Known) {
  const right = 'recovery.contact.make';
  const { id, currency, late } = a.late.loan;
  const { f, set } = useForm({ how: 'call' as keyof typeof hows, who: 'client' as keyof typeof spoke, on: a.day, at: '', said: '', reason: '' as keyof typeof reasons | '', amount: '', pay_on: '', remind: true }, right);
  const saving = useSaving(right);
  const talked = f.who === 'client' || f.who === 'guarantor';
  const promise = talked && (f.amount.trim() !== '' || f.pay_on !== '');
  const outside = f.how !== 'branch' && f.at !== '' && (f.at < a.from || f.at > a.until);
  return (
    <Form title="Write down a contact" right={right} atOnce action="Save" saving={saving} fields={['how', 'who', 'on', 'at', 'said', 'reason', 'amount', 'pay_on']} onSave={async () => {
      if (!f.at) return saving.miss('at');
      const body = {
        version: a.late.version, how: f.how, who: f.who, on: f.on, at: f.at, said: f.said.trim() || undefined, reason: (talked && f.reason) || undefined,
        ...(promise ? { amount: f.amount.trim() ? typed(f.amount) : undefined, pay_on: f.pay_on || undefined, remind: f.remind } : {}),
      };
      if (await saving.save({ id, ...body }, (header) => core.POST('/late-loans/{id}/contacts', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="How" value={f.how} onChange={(e) => set('how', e.target.value as typeof f.how)} options={options(hows)} problem={saving.at('how')} />
        <SelectField label="Who did you speak with" value={f.who} onChange={(e) => set('who', e.target.value as typeof f.who)} options={options(spoke)} />
        <TextField label="Day" type="date" required max={a.day} value={f.on} onChange={(e) => set('on', e.target.value)} problem={saving.at('on')} />
        <TextField label="Time" type="time" required value={f.at} onChange={(e) => set('at', e.target.value)} problem={saving.at('at')} hint={`Calls and visits are allowed from ${a.from} to ${a.until}`} />
        {talked && <SelectField label="Why the client pays late" value={f.reason} onChange={(e) => set('reason', e.target.value as typeof f.reason)} options={[{ value: '', name: 'Not said' }, ...options(reasons)]} />}
      </Fields>
      {outside && <Note tone="wait">This is not in the allowed hours. It is kept and marked, and your manager sees it.</Note>}
      {f.who === 'family' && <Note tone="wait">Say only that the client shall call you. Nobody else may hear about the loan.</Note>}
      <TextArea label="What was said" required={f.who !== 'nobody'} maxLength={1000} value={f.said} onChange={(e) => set('said', e.target.value)} problem={saving.at('said')} />
      {talked && (
        <Fields>
          <TextField label="Promises to pay" inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`${currency}, empty for no promise. Past due: ${amount(late)}`} />
          <TextField label="On which day" type="date" min={a.day} value={f.pay_on} onChange={(e) => set('pay_on', e.target.value)} problem={saving.at('pay_on')} />
        </Fields>
      )}
      {promise && <CheckField label="Remind the client one day before" checked={f.remind} onChange={(e) => set('remind', e.target.checked)} />}
      {promise && a.late.promise && <Note>This takes the place of the promise for {fullDay(a.late.promise.pay_on)}.</Note>}
    </Form>
  );
}

/** A letter to the client or a guarantor. Its words are shown before it goes out. */
export function Letter({ a, done }: Known) {
  const right = 'recovery.letter.make';
  const { id, client } = a.late.loan;
  const { f, set, setForm } = useForm({ letter: 'first' as keyof typeof letters, to: client.id, way: 'paper' as keyof typeof ways, language: '' }, right);
  const saving = useSaving(right);
  const receivers = f.letter === 'guarantor' ? a.guarantors : [client];
  const language = f.way === 'paper' ? f.language || undefined : undefined;
  const text = useLoad<Schemas['LateLetterText']>(JSON.stringify([f.letter, f.to, language]), async (signal) => (f.to ? core.GET('/late-loans/{id}/letter-text', { params: { path: { id }, query: { letter: f.letter, to: f.to, language } }, signal }) : {}));
  if (a.late.complaint) return <Card><Note tone="wait">The client has an open complaint about a loan. Answer it before a letter goes out.</Note></Card>;
  return (
    <>
        <Form title="Letter" right={right} saving={saving} fields={['letter', 'to', 'way']} onSave={async () => {
          if (!f.to) return saving.miss('to');
          const body = { version: a.late.version, letter: f.letter, to: f.to, way: f.way, language };
          if (await saving.save({ id, ...body }, (header) => core.POST('/late-loans/{id}/letters', { params: { path: { id }, header }, body }))) done();
        }}>
          <Fields>
            <SelectField label="Which letter" value={f.letter} onChange={(e) => {
              const letter = e.target.value as typeof f.letter;
              setForm((now) => ({ ...now, letter, to: letter === 'guarantor' ? a.guarantors[0]?.id ?? '' : client.id, language: '' }));
            }} options={options(letters).filter((o) => o.value !== 'guarantor' || a.guarantors.length > 0)} problem={saving.at('letter')} />
            <SelectField label="To" value={f.to} onChange={(e) => setForm((now) => ({ ...now, to: e.target.value, language: '' }))} options={receivers.map((r) => ({ value: r.id, name: r.name }))} problem={saving.at('to')} />
            <SelectField label="How" value={f.way} onChange={(e) => set('way', e.target.value as typeof f.way)} options={options(ways)} problem={saving.at('way')} />
            {f.way === 'paper' && text.data && text.data.languages.length > 1 && <SelectField label="Language" value={text.data.language} onChange={(e) => set('language', e.target.value)} options={text.data.languages.map((l) => ({ value: l, name: languageName(l) }))} />}
          </Fields>
          <p className="soft">{f.way === 'sms' ? 'The SMS goes out when a second person agreed.' : 'When a second person agreed, it can be printed from the history. A manager signs it.'}</p>
        </Form>
      <Loaded from={text}>{(t) => (
        <article className="letter no-print" lang={t.language}><h2>{t.title}</h2>{t.body}</article>
      )}</Loaded>
    </>
  );
}

const means: Record<keyof typeof decisions, string> = {
  new_terms: 'Give the loan new terms on its page afterwards. That goes through its own approval.',
  guarantor: 'Send a letter to the guarantor and write down what was agreed.',
  security: 'The security of this loan can be taken and sold after this.',
  court: 'Write down the case under Court. The security can be taken too.',
  write_off: 'Write the loan off on its page afterwards. That goes through its own approval.',
  wait: 'No step comes before this day.',
};

/** Ends all steps that have come. The work itself is done where it belongs. */
export function Decide({ a, done }: Known) {
  const right = 'recovery.decision.make';
  const { id } = a.late.loan;
  const { f, set } = useForm({ decision: '' as keyof typeof decisions | '', why: '', until: '' }, right);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const saving = useSaving(right);
  return (
    <Form title="Decision" right={right} saving={saving} fields={['decision', 'why', 'until', 'files']} onSave={async () => {
      if (!f.decision) return saving.miss('decision');
      const body = { version: a.late.version, decision: f.decision, why: f.why.trim(), files: files.map((x) => x.id), until: (f.decision === 'wait' && f.until) || undefined };
      if (await saving.save({ id, ...body }, (header) => core.POST('/late-loans/{id}/decisions', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What we do" required value={f.decision} onChange={(e) => set('decision', e.target.value as typeof f.decision)} options={[{ value: '', name: 'Choose' }, ...options(decisions).filter((d) => (d.value !== 'write_off' || !a.late.lost) && (d.value !== 'guarantor' || a.guarantors.length > 0) && (d.value !== 'security' || a.securities.length > 0))]} problem={saving.at('decision')} />
        {f.decision === 'wait' && <TextField label="Until" type="date" required min={a.day} value={f.until} onChange={(e) => set('until', e.target.value)} problem={saving.at('until')} hint="At most 90 days" />}
      </Fields>
      {f.decision && <Note>{means[f.decision]}</Note>}
      <TextArea label="Why" required maxLength={1000} value={f.why} onChange={(e) => set('why', e.target.value)} problem={saving.at('why')} />
      <Fields><FilesField label="Papers" value={files} onChange={setFiles} problem={saving.at('files')} /></Fields>
    </Form>
  );
}
