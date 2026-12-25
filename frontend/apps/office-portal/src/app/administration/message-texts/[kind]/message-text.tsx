'use client';

import { useState } from 'react';
import { Button, Card, Details, Fields, Note, PageHead, Pills, SelectField, Table, Tabs, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { channelNames, SendTest, waitText, type Channel } from '../../../../shared/messages';
import { Form, fullTime, Loaded } from '@binas/staff-web/parts';
import { filled, smsSize } from '../../../../shared/sms';

type Full = Schemas['MessageKindFull'];
type Texts = Record<string, { title: string; body: string }>;
const byLanguage = (list: Schemas['MessageText'][]): Texts => Object.fromEntries(list.map(({ language, title, body }) => [language, { title, body }]));

export function MessageText({ kind }: { kind: string }) {
  const full = useLoad(kind, (signal) => core.GET('/message-kinds/{kind}', { params: { path: { kind } }, signal }));
  return <Loaded from={full}>{(k) => <Edit full={k} done={full.again} />}</Loaded>;
}

const firsts = [{ value: 'sms', name: 'SMS' }, { value: 'email', name: 'Email' }, { value: 'sms,email', name: 'SMS and email' }];
const waits = [30, 60, 120, 300, 900, 3600, 14400, 86400];

function Edit({ full, done }: { full: Full; done: () => void }) {
  const { kind, fields, languages, main_language: main } = full;
  const code = kind.class === 'code';
  const [open, setOpen] = useState(0);
  const [language, setLanguage] = useState(main);
  const { f, set } = useForm({ first: kind.first.join(','), second: kind.second ?? '', after: kind.second_after || 120, texts: byLanguage(full.texts) }, 'messages.rule.save');
  const saving = useSaving();
  const has = (l: string) => !!(f.texts[l]?.title.trim() || f.texts[l]?.body.trim());
  const sent = languages.filter((l) => has(l.code));
  const nameOf = (l: string) => languages.find((x) => x.code === l)?.name ?? l;
  const text = f.texts[language] ?? { title: '', body: '' };
  const write = (part: Partial<typeof text>) => set('texts', { ...f.texts, [language]: { ...text, ...part } });
  const place = `texts.${sent.findIndex((l) => l.code === language)}.`;
  // A problem can be in the text of a language that is not open.
  const wrong = /^texts\.(\d+)\./.exec(saving.problem?.field ?? '');
  const other = wrong ? sent[Number(wrong[1])] : undefined;
  const preview = filled((has(language) ? text : f.texts[main])?.body ?? '', fields);
  const title = filled((has(language) ? text : f.texts[main])?.title ?? '', fields);

  const save = async () => {
    const body: Schemas['MessageKindInput'] = {
      version: kind.version, first: f.first.split(',').filter(Boolean) as Channel[], second: ((f.first && f.second) || undefined) as Channel | undefined, second_after: f.after,
      texts: sent.map((l) => ({ language: l.code, ...f.texts[l.code]! })),
    };
    if (await saving.save(body, (header) => core.PUT('/message-kinds/{kind}', { params: { path: { kind: kind.kind }, header }, body }))) done();
  };

  return (
    <>
      <PageHead title={kind.name} crumb="Message texts" />
      <Tabs label={kind.name} open={open} onOpen={setOpen} items={[
        { name: 'Text', content: (
          <>
            <Form right="messages.rule.save" title="Text and ways" saving={saving} fields={['first', 'second', 'second_after', ...(other ? [saving.problem!.field!] : [])]} onSave={() => void save()}>
              <Pills label="Language" value={language} onChange={setLanguage} options={languages.map((l) => ({ value: l.code, name: has(l.code) ? l.name : `${l.name} (no text)` }))} />
              {!has(language) && <Note tone="wait">No {nameOf(language)} text yet. {nameOf(main)} is used until it is ready.</Note>}
              {other && other.code !== language && <Note tone="bad">Look at the {other.name} text. {saving.problem!.text}</Note>}
              <TextField label="Title" wide maxLength={100} lang={language} required={language === main} value={text.title} onChange={(e) => write({ title: e.target.value })} problem={saving.at(`${place}title`)} hint="The subject of an email. An SMS has no title." />
              <TextArea label="Text" maxLength={600} lang={language} required={language === main} value={text.body} onChange={(e) => write({ body: e.target.value })} problem={saving.at(`${place}body`)} />
              <div className="row">
                {fields.map((x) => <Button key={x.name} onClick={() => write({ body: `${text.body}${text.body && !text.body.endsWith(' ') ? ' ' : ''}[${x.name}]` })}>Add {x.text.toLowerCase()}</Button>)}
              </div>
              <Fields>
                <SelectField label="First" value={f.first} disabled={code} onChange={(e) => set('first', e.target.value)} options={[...firsts, ...(kind.can_be_off ? [{ value: '', name: 'Do not send' }] : [])]} problem={saving.at('first')} hint={code ? 'A code goes to the registered phone only.' : f.first ? undefined : 'Clients do not hear this any more.'} />
                {f.first && <SelectField label="If it does not arrive" value={f.second} onChange={(e) => set('second', e.target.value as Channel)} problem={saving.at('second')}
                  options={[{ value: '', name: 'Nothing' }, ...(['sms', 'sms_second', 'email'] as const).filter((c) => !code || c === 'sms_second').map((c) => ({ value: c, name: channelNames[c] }))]} />}
                {f.first && f.second && <SelectField label="After" value={String(f.after)} onChange={(e) => set('after', Number(e.target.value))} problem={saving.at('second_after')}
                  options={[...new Set([...waits, f.after])].sort((a, b) => a - b).map((s) => ({ value: String(s), name: waitText(s) }))} />}
              </Fields>
            </Form>
            <Card title="Preview">
              <Details items={[['Title', title], ['Text', <span key="text" lang={has(language) ? language : main}>{preview}</span>]]} />
              <Table label="SMS" rows={sent} rowKey={(l) => l.code} columns={[
                { name: 'SMS', cell: (l) => l.name },
                { name: 'Letters', right: true, cell: (l) => smsSize(filled(f.texts[l.code]!.body, fields)).letters },
                { name: 'Parts', right: true, cell: (l) => smsSize(filled(f.texts[l.code]!.body, fields)).parts },
              ]} />
              <p>Each part is paid. One part holds 160 letters in English and 70 in Amharic.</p>
            </Card>
            <SendTest connection={f.first === 'email' ? 'email' : 'sms'} title={title} text={preview} />
          </>
        ) },
        { name: 'Older versions', content: <Older full={full} nameOf={nameOf} use={(texts) => { set('texts', byLanguage(texts)); setOpen(0); }} /> },
      ]} />
    </>
  );
}

function Older({ full, nameOf, use }: { full: Full; nameOf: (language: string) => string; use: (texts: Schemas['MessageText'][]) => void }) {
  if (!full.older.length) return <Card><p>No older version. Each change of a text is kept here with its date.</p></Card>;
  return full.older.map((o) => (
    <Card key={o.version} title={`Version ${o.version}`} right={<Button aria-label={`Use version ${o.version} again`} onClick={() => use(o.texts)}>Use again</Button>}>
      <p>Saved {fullTime(o.saved_at)}</p>
      <Details items={o.texts.map((t) => [nameOf(t.language), <span key={t.language} lang={t.language}>{t.body}</span>])} />
    </Card>
  ));
}
