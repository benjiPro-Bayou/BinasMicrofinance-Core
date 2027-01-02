'use client';

import { useState } from 'react';
import { Button, Card, Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useSaving } from '@binas/staff-web/data';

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
  interrupted: 'The connection broke while it was sent, so it is not sent again',
  stopped: 'The message to many clients was stopped',
  hook_failing: 'The other system reports a problem',
  not_encrypted: 'The connection is not encrypted',
};
export const reasonText = (code: string) => reasons[code] ?? code;

/** Sends one real message, so it needs a click of its own. The core puts TEST before every text. */
export function SendTest({ connection, title, text, disabled, heading = 'Send a test' }: { connection: Schemas['ConnectionName']; title: string; text: string; disabled?: string; heading?: string }) {
  const [answer, setAnswer] = useState<Schemas['ConnectionTested']>();
  const saving = useSaving();
  const files = connection === 'files';
  const send = async () => {
    setAnswer(undefined);
    const body = { title, text };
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
          <p>{files ? 'Saves a small file and removes it again.' : connection === 'email' ? 'Goes to your own email address.' : 'Goes to your own registered phone.'}</p>
          {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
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
