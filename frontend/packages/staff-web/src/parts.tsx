'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import type { ReactNode } from 'react';
import { Button, Card, Fields, Note, TextField } from '@binas/ui-web';
import { fullDay } from '@binas/format';
import type { Schemas } from '@binas/api-client';
import type { Saving, usePages } from './data';
import { useRights } from './me';
import type { Problem } from './problems';
import { useUploading } from './uploading';

export { fullDay };

/** Day and time as the clock of this computer shows them. */
export function fullTime(moment: string) {
  const at = new Date(moment);
  const two = (n: number) => String(n).padStart(2, '0');
  return `${fullDay(`${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`)}, ${two(at.getHours())}:${two(at.getMinutes())}`;
}

/** Shows what comes, what is wrong, or the content once it is there. */
export function Loaded<T>({ from, children }: { from: { data?: T; problem?: Problem }; children: (data: T) => ReactNode }) {
  if (from.problem) return <Note tone={from.problem.code === 'not_signed_in' ? 'info' : 'bad'}>{from.problem.text}</Note>;
  if (from.data === undefined) return <Card><span className="loading-line" /><span className="loading-line" /></Card>;
  return <>{children(from.data)}</>;
}

/** The request that a change became. */
export function SentForApproval({ of: { request_id, number } }: { of: Schemas['Waits'] }) {
  const workspace = usePathname().split('/')[1];
  return <>Sent for approval as <Link href={`/${workspace}/to-check/${request_id}`}>request {number}</Link>. Nothing changes until a second person approves.</>;
}

/** What became of a button that is not in a form. */
export const Went = ({ saving: { problem, sent } }: { saving: Saving }) =>
  problem ? <Note tone="bad">{problem.text}</Note> : sent ? <Note tone="good"><SentForApproval of={sent} /></Note> : null;

/** A form with its button, which sends the change for approval. A problem that belongs to no field is shown above the button. */
export function Form({ title, right, action, atOnce, wrong, hideSend, saving, fields, onSave, onCancel, children }: {
  title?: string;
  /** Without this right somebody can only look. */
  right: string;
  action?: string;
  /** Has its own way with a second person, so it is not sent for approval. */
  atOnce?: boolean;
  /** Something is wrong that the core need not say. */
  wrong?: boolean;
  /** Not the last step yet. */
  hideSend?: boolean;
  saving: Saving;
  /** The fields that show their own problem. With a dot at the end, all lines of a list. */
  fields: string[];
  onSave: () => void;
  onCancel?: () => void;
  children: ReactNode;
}) {
  const { problem, busy, saved, sent } = saving;
  const may = useRights().makes(right);
  const waits = useUploading();
  const elsewhere = !fields.some((f) => f === problem?.field || (f.endsWith('.') && problem?.field?.startsWith(f)));
  if (sent) {
    return (
      <Card title={title}>
        <Note tone="good"><SentForApproval of={sent} /></Note>
        <div className="row"><Button onClick={onCancel ?? saving.back}>{onCancel ? 'Close' : 'Back to the form'}</Button></div>
      </Card>
    );
  }
  return (
    <form noValidate onSubmit={(e) => { e.preventDefault(); if (may && !busy && !waits && !hideSend) { saving.begin(right); onSave(); } }}>
      <Card title={title}>
        {may ? children : <fieldset className="only-look" disabled>{children}</fieldset>}
        {!may && <Note>You can look at this, but not change it.</Note>}
        {may && !atOnce && !hideSend && <Fields><TextField label="Note for the second person" maxLength={300} value={saving.note} onChange={(e) => saving.setNote(e.target.value)} hint="Why, if it is not clear" /></Fields>}
        {problem && elsewhere && <Note tone="bad">{problem.text}{problem.field && ` (${problem.field})`}</Note>}
        {saved && !problem && <Note tone="good">Saved.</Note>}
        {((may && !hideSend) || onCancel) && (
          <div className="row">
            {may && !hideSend && <Button look="main" type="submit" disabled={busy || waits || wrong}>{busy ? 'Sending' : waits ? 'Uploading files' : action ?? 'Send for approval'}</Button>}
            {onCancel && <Button onClick={onCancel}>Cancel</Button>}
          </div>
        )}
      </Card>
    </form>
  );
}

/** For lists by time, which are never counted. */
export const NewestFirst = ({ pages, next, order = 'The newest first' }: { pages: ReturnType<typeof usePages>; next?: string; order?: string }) => (
  <div className="pager">
    <span>{order}</span>
    <div className="row">
      <Button disabled={!pages.previous} onClick={pages.previous}>Previous</Button>
      <Button disabled={!next} onClick={pages.next(next)}>Next</Button>
    </div>
  </div>
);
