'use client';

import Link from 'next/link';
import { Card, CheckField, Details, Fields, Note, PageHead, SelectField, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { SendTest } from '../../../../shared/messages';
import { Form, Loaded } from '@binas/staff-web/parts';

type Connection = Schemas['Connection'];
type Sender = Schemas['ConnectionSender'];

export function ExternalServices() {
  const list = useLoad('connections', (signal) => core.GET('/connections', { signal }));
  return (
    <>
      <PageHead title="External services" crumb="All system" />
      <Loaded from={list}>
        {({ items }) => {
          const edit = (name: Schemas['ConnectionName'], title: string) => items.filter((c) => c.name === name).map((c) => <Edit key={name} connection={c} title={title} done={list.again} />);
          return (
            <Tabs label="External services" items={[
              { name: 'Email', content: edit('email', 'Mail server') },
              { name: 'SMS', content: <>{edit('sms', 'First SMS company')}{edit('sms_second', 'Second SMS company')}</> },
              { name: 'File storage', content: edit('files', 'Storage of documents and photos') },
              { name: 'Push messages', content: <Card title="Push messages"><p>Push messages to phones come with the client app (stage 3). Until then a message goes by SMS or email.</p></Card> },
            ]} />
          );
        }}
      </Loaded>
    </>
  );
}

const senders: Record<Sender, string> = {
  none: 'Not set up', test: 'Test sender', gateway: 'SMS company', smtp: 'Mail server', s3: 'S3 file storage',
};
const real = { sms: 'gateway', sms_second: 'gateway', email: 'smtp', files: 's3' } as const;
const encryptions = [{ value: 'tls', name: 'TLS' }, { value: 'starttls', name: 'STARTTLS' }, { value: 'none', name: 'None (only for tests)' }];

function Edit({ connection: c, title, done }: { connection: Connection; title: string; done: () => void }) {
  const { f, set } = useForm({
    sender: c.sender, address: c.address, port: c.port || 587, encryption: c.port ? c.encryption : c.name === 'email' ? 'starttls' as const : c.encryption,
    from_name: c.from_name, from_address: c.from_address, bucket: c.bucket, reports: c.reports,
  }, 'messages.connection.save');
  const saving = useSaving();
  const sms = f.sender === 'gateway';
  const mail = f.sender === 'smtp';
  const files = f.sender === 's3';
  const choices: Sender[] = ['none', ...(c.test_sender ? ['test' as const] : []), real[c.name]];
  return (
    <>
      <Form right="messages.connection.save" title={title} saving={saving} fields={['sender', 'address', 'port', 'encryption', 'from_name', 'from_address', 'bucket']} onSave={async () => {
        const body = { ...f, version: c.version, port: mail ? f.port : 0 };
        if (await saving.save({ name: c.name, ...body }, (header) => core.PUT('/connections/{connection}', { params: { path: { connection: c.name }, header }, body }))) done();
      }}>
        <Fields>
          <SelectField label="Sender" value={f.sender} onChange={(e) => set('sender', e.target.value as Sender)} problem={saving.at('sender')} options={choices.map((s) => ({ value: s, name: senders[s] }))} />
          {(sms || mail || files) && <TextField label={sms ? 'Address' : 'Host'} required maxLength={200} value={f.address} onChange={(e) => set('address', e.target.value)} problem={saving.at('address')} hint={sms ? 'Starts with https://' : undefined} />}
          {mail && <TextField label="Port" type="number" min={1} max={65535} required value={f.port} onChange={(e) => set('port', Number(e.target.value))} problem={saving.at('port')} />}
          {(mail || files) && <SelectField label="Encryption" value={f.encryption} onChange={(e) => set('encryption', e.target.value as 'tls')} problem={saving.at('encryption')} options={files ? encryptions.filter((e) => e.value !== 'starttls') : encryptions} />}
          {(sms || mail) && <TextField label="From name" required={sms} maxLength={60} value={f.from_name} onChange={(e) => set('from_name', e.target.value)} problem={saving.at('from_name')} />}
          {mail && <TextField label="From email" type="email" required maxLength={120} value={f.from_address} onChange={(e) => set('from_address', e.target.value)} problem={saving.at('from_address')} />}
          {files && <TextField label="Bucket" required maxLength={63} value={f.bucket} onChange={(e) => set('bucket', e.target.value)} problem={saving.at('bucket')} />}
        </Fields>
        {sms && <CheckField label="The company reports whether an SMS arrived" checked={f.reports} onChange={(e) => set('reports', e.target.checked)} />}
        {(sms || mail || files) && <Details items={[['Password', <Link key="secret" href={`/administration/secrets-vault/${c.name}`}>In the secrets vault</Link>]]} />}
        {f.sender === 'test' && <Note tone="wait">Nothing is sent. The text, also a sign in code, is shown in the answer of the system. The live system refuses this sender.</Note>}
      </Form>
      <SendTest heading={`Send a test: ${title.toLowerCase().replace('sms', 'SMS')}`} connection={c.name} title="Test" text="This is a test of Binas Core." disabled={c.sender === 'none' ? 'Save a sender first.' : undefined} />
    </>
  );
}
