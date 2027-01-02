'use client';

import { useState } from 'react';
import { Button, CheckField, Fields, Note, Pills, Table, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import type { Saving } from '@binas/staff-web/data';
import { filled, smsSize } from '../../../shared/sms';

export type Text = Schemas['MessageText'];
export type Way = Schemas['BulkWay'];
export type Languages = Schemas['MenuLanguage'][];
export type Field = { name: string; text: string; sample: string };

export const purposes = [{ value: 'notice', name: 'News about our service' }, { value: 'offer', name: 'Offer, only for clients who said yes to offers' }];
export const wayNames: Record<Schemas['BulkResult']['way'], string> = { app: 'In the app', sms: 'SMS', email: 'Email' };
export const count = (n: number) => n.toLocaleString('en');
/** Only languages with words go to the core. */
export const written = (texts: Text[]) => texts.filter((t) => t.title.trim() || t.body.trim());

/** The words of a message to many clients, one language at a time. */
export function Words({ languages, value, onChange, saving, fields = [] }: { languages: Languages; value: Text[]; onChange: (next: Text[]) => void; saving: Saving; fields?: Field[] }) {
  const main = languages[0]?.language ?? '';
  const [chosen, setChosen] = useState<string>();
  const language = chosen ?? main;
  const of = (l: string) => value.find((t) => t.language === l) ?? { language: l, title: '', body: '' };
  const has = (l: string) => written([of(l)]).length > 0;
  const text = of(language);
  const name = languages.find((l) => l.language === language)?.name;
  const write = (part: Partial<Text>) => onChange([...value.filter((t) => t.language !== language), { ...text, ...part }]);
  const sent = written(value);
  return (
    <div className="stack">
      <Pills label="Language" value={language} onChange={setChosen} options={languages.map((l) => ({ value: l.language, name: has(l.language) ? l.name : `${l.name} (no text)` }))} />
      {!has(language) && language !== main && <Note tone="wait">Clients who chose {name} get the {languages[0]?.name} text until this one is written.</Note>}
      <TextField label="Title" wide maxLength={100} lang={language} required={language === main} value={text.title} onChange={(e) => write({ title: e.target.value })} problem={saving.at('title')} hint="Above the text in the app, and the subject of an email. An SMS has no title." />
      <TextArea label="Text" maxLength={600} lang={language} required={language === main} value={text.body} onChange={(e) => write({ body: e.target.value })} problem={saving.at('texts') ?? saving.at('body')} />
      {fields.length > 0 && (
        <div className="row">
          {fields.map((x) => <Button key={x.name} onClick={() => write({ body: `${text.body}${text.body && !text.body.endsWith(' ') ? ' ' : ''}[${x.name}]` })}>Add {x.text}</Button>)}
        </div>
      )}
      {sent.length > 0 && (
        <Table label="Size of the SMS" rows={sent} rowKey={(t) => t.language} columns={[
          { name: 'SMS', cell: (t) => languages.find((l) => l.language === t.language)?.name ?? t.language },
          { name: 'Letters', right: true, cell: (t) => smsSize(filled(t.body, fields)).letters }, { name: 'Parts to pay', right: true, cell: (t) => smsSize(filled(t.body, fields)).parts },
        ]} />
      )}
    </div>
  );
}

export function Ways({ value, onChange, saving }: { value: Way[]; onChange: (next: Way[]) => void; saving: Saving }) {
  const put = (way: Way, on: boolean) => onChange((['sms', 'email'] as const).filter((w) => (w === way ? on : value.includes(w))));
  return (
    <fieldset>
      <legend>Also outside the app</legend>
      <Fields>
        <CheckField label="By SMS" checked={value.includes('sms')} onChange={(e) => put('sms', e.target.checked)} />
        <CheckField label="By email" checked={value.includes('email')} onChange={(e) => put('email', e.target.checked)} />
      </Fields>
      {saving.at('ways') && <Note tone="bad">{saving.at('ways')}</Note>}
      <p className="soft">Everybody finds the message in the app, also later. Clients can switch SMS and email off for themselves.</p>
    </fieldset>
  );
}

export function Results({ name, rows }: { name: string; rows: Schemas['BulkResult'][] }) {
  return (
    <>
      <Table label={`What became of ${name}`} rows={rows} rowKey={(r) => r.way} empty="Nobody got it yet." columns={[
        { name: 'Way', cell: (r) => wayNames[r.way] }, { name: 'Waiting', right: true, cell: (r) => count(r.waiting) }, { name: 'Sent', right: true, cell: (r) => count(r.sent) },
        { name: 'Arrived', right: true, cell: (r) => (r.way === 'email' ? 'Not known' : count(r.arrived)) }, { name: 'Opened', right: true, cell: (r) => (r.way === 'app' ? count(r.opened) : 'Not known') }, { name: 'Failed', right: true, cell: (r) => count(r.failed) },
      ]} />
      <p className="soft">A message that broke off on its way counts as failed and is not sent again, so nobody gets it twice.</p>
    </>
  );
}
