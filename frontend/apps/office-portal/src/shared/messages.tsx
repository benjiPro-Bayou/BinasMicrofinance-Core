'use client';

import { useState } from 'react';
import { Button, Card, Fields, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../core';
import { useSaving } from './data';

export type Channel = Schemas['MessageChannel'];
export const channelNames: Record<Channel, string> = { sms: 'SMS', sms_second: 'Second SMS company', email: 'Email' };

export const waitText = (seconds: number) => {
  const [n, unit] = seconds % 3600 === 0 ? [seconds / 3600, 'hour'] : seconds % 60 === 0 ? [seconds / 60, 'minute'] : [seconds, 'second'];
  return `${n} ${unit}${n === 1 ? '' : 's'}`;
};

/** Why a message or a hook did not get through. */
const reasons: Record<string, string> = {
  not_set_up: 'This service is not set up',
  no_access: 'The password in the secrets vault is missing or wrong',
  no_answer: 'The service does not answer',
  no_address: 'No phone number or email address',
  no_text: 'No text',
  not_arrived: 'It did not arrive',
  refused_by_company: 'The company refused it',
  test_sender_off: 'The test sender is not allowed here',
  address_inside: 'This address is inside our own network',
  address_wrong: 'The address is wrong',
  hook_failing: 'The other system reports a problem',
  not_encrypted: 'The connection is not encrypted',
};
export const reasonText = (code: string) => reasons[code] ?? code;

/** Sends one real message, so it needs a click of its own. The core puts TEST before every text. */
export function SendTest({ connection, title, text, disabled, heading = 'Send a test' }: { connection: Schemas['ConnectionName']; title: string; text: string; disabled?: string; heading?: string }) {
  const [to, setTo] = useState('');
  const [answer, setAnswer] = useState<Schemas['ConnectionTested']>();
  const saving = useSaving();
  const files = connection === 'files';
  const send = async () => {
    setAnswer(undefined);
    const body = { to, title, text };
    await saving.save({ connection, ...body }, async (header) => {
      const got = await core.POST('/connections/{connection}/test', { params: { path: { connection }, header }, body });
      setAnswer(got.data);
      return got;
    });
  };
  return (
    <Card title={heading}>
      {disabled ? <p>{disabled}</p> : (
        <form className="stack" noValidate onSubmit={(e) => { e.preventDefault(); if (!saving.busy) void send(); }}>
          {files ? <p>Saves a small file and removes it again.</p> : (
            <Fields>
              <TextField label={connection === 'email' ? 'To this email address' : 'To this phone number'} type={connection === 'email' ? 'email' : 'tel'} required value={to} onChange={(e) => setTo(e.target.value)} problem={saving.at('to')} />
            </Fields>
          )}
          {saving.problem && saving.problem.field !== 'to' && <Note tone="bad">{saving.problem.text}</Note>}
          <div className="row"><Button type="submit" disabled={saving.busy}>{saving.busy ? 'Sending' : 'Send a test'}</Button></div>
        </form>
      )}
      {answer && !answer.ok && <Note tone="bad">The test failed. {reasonText(answer.problem ?? '')}.</Note>}
      {answer?.ok && (
        <Note tone="good">
          {files ? 'The file storage works.' : answer.test ? 'The test sender took this text. Nothing was sent.' : 'The service took the test. Look if it arrives.'}
          {answer.text && <p><strong>{answer.text}</strong></p>}
          {answer.parts > 0 && <p>SMS parts: {answer.parts}</p>}
        </Note>
      )}
    </Card>
  );
}
