'use client';

import Link from 'next/link';
import { Printer } from 'lucide-react';
import { useState } from 'react';
import { Button, Card, CheckField, Chip, Details, Fields, Note, PageHead, SelectField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { home, homeLink } from './edit';
import { Schedule } from '@binas/staff-web/loans/parts';
import { read } from '@binas/staff-web/loans/words';

type Sheet = Schemas['LoanFacts'];
const right = 'loans.answer.record';

export function FactsPage({ id, client }: { id: string; client: string }) {
  const [language, setLanguage] = useState<string | undefined>(() => corrected(right, client)?.content.language as string | undefined);
  const facts = useLoad(`facts ${id} ${client} ${language}`, (signal) => core.GET('/loan-applications/{id}/facts/{client}', { params: { path: { id, client }, query: { language } }, signal }));
  return (
    <Loaded from={facts}>{(s) => (
      <>
        <div className="stack no-print">
          <PageHead title={`Loan facts for ${s.client.name}`} crumb={<>{homeLink} / <Link href={`${home}/${id}`}>{s.number}</Link></>}>
            {s.answer && <Chip tone={s.answer === 'yes' ? 'good' : 'bad'}>{s.answer === 'yes' ? 'Accepted' : 'Said no'}</Chip>}
            <Button icon={Printer} onClick={() => window.print()}>Print</Button>
          </PageHead>
          {!s.answer && <Fields><SelectField label="Language of the client" value={s.language} onChange={(e) => setLanguage(e.target.value)} options={s.languages.map((l) => ({ value: l.code, name: l.there ? l.name : `${l.name}, no words yet` }))} /></Fields>}
          {!s.in_language && <Note tone="wait">Nobody has written the words in this language yet. Print the sheet in English and read it out in the language of the client.</Note>}
        </div>
        <Paper of={s} />
        <Answer key={`${s.version} ${s.language}`} id={id} of={s} done={facts.again} />
      </>
    )}</Loaded>
  );
}

/** One page that the client can take home. */
function Paper({ of: s }: { of: Sheet }) {
  const word = (key: string) => s.words[key] ?? key;
  const lines = (list: Sheet['cost']) => list.map((l): [string, string] => [l.name, read(l.says)]);
  return (
    <div className="stack" lang={s.in_language ? s.language : 'en'}>
      <Card title={`${s.title}, ${s.institution}`}>
        <Details items={[[word('client'), s.client.name], [word('loan'), String(s.number)], [word('accept_until'), fullDay(s.until)]]} />
        <h3>{word('cost')}</h3>
        <Details items={lines(s.cost)} />
        <h3>{word('good_to_know')}</h3>
        <Details items={[...(s.pays_back ? [['This loan pays back', s.pays_back.map((r) => `${r.number}, ${s.terms.currency} ${amount(r.amount)}`).join('; ')] as [string, string]] : []), ...lines(s.good_to_know)]} />
      </Card>
      <h2>{word('schedule')}</h2>
      <Schedule of={s.terms} label={word('schedule')} names={s.words} />
      <Card>
        <p>{word('i_read')}</p>
        <Details items={[[word('signature'), <span key="s" className="sign-line" />], [word('witness'), <span key="w" className="sign-line" />], [word('date'), <span key="d" className="sign-line" />]]} />
      </Card>
    </div>
  );
}

function Answer({ id, of: s, done }: { id: string; of: Sheet; done: () => void }) {
  const client = s.client.id;
  const back = corrected(right, client);
  const { f, set } = useForm({ answer: (s.answer ? 'no' : 'yes') as 'yes' | 'no', read_out: false }, right, client);
  const [files, setFiles] = useState<FileFacts[]>(() => back?.files ?? []);
  const saving = useSaving(undefined, client);
  if (s.answer === 'no') return <Note>{s.client.name} said no on {fullDay(s.answered_on!)}.</Note>;
  return (
    <div className="no-print">
      {s.answer === 'yes' && <Note tone="good">{s.client.name} accepted on {fullDay(s.answered_on!)}. Until the money is paid out the client can still say no.</Note>}
      <Form title="What the client says" right={right} saving={saving} fields={['files', 'read_out', 'answer']} onSave={async () => {
        const body = { version: s.version, ...f, language: s.language, files: files.map((x) => x.id) };
        if (await saving.save({ id, client, ...body }, (header) => core.POST('/loan-applications/{id}/facts/{client}', { params: { path: { id, client }, header }, body }))) done();
      }}>
        <Fields>
          <SelectField label="Answer" value={f.answer} onChange={(e) => set('answer', e.target.value as 'yes')} options={[...(s.answer ? [] : [{ value: 'yes', name: 'Accepts the loan' }]), { value: 'no', name: 'Does not want it' }]} />
          <FilesField label="Signed sheet" required={f.answer === 'yes'} value={files} onChange={setFiles} problem={saving.at('files')} hint="A photo or a PDF" />
        </Fields>
        <CheckField label="Somebody read the sheet out to the client in this language" checked={f.read_out} onChange={(e) => set('read_out', e.target.checked)} />
        {saving.at('read_out') && <Note tone="bad">{saving.at('read_out')}</Note>}
      </Form>
    </div>
  );
}
