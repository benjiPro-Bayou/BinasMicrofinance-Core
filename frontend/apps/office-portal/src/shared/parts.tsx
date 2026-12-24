'use client';

import type { ReactNode } from 'react';
import { Button, Card, Note } from '@binas/ui-web';
import { fullDay } from '@binas/format';
import type { Saving } from './data';
import { useRights } from './me';
import type { Problem } from './problems';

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

/**
 * A form with its button. A problem that belongs to no field is shown above the button.
 * With maker and checker (piece 1H) this button sends the change for approval.
 */
export function Form({ title, right, action = 'Save', saving, fields, onSave, onCancel, children }: {
  title?: string;
  /** Without this right somebody can only look. */
  right: string;
  action?: string;
  saving: Saving;
  /** The fields that show their own problem. */
  fields: string[];
  onSave: () => void;
  onCancel?: () => void;
  children: ReactNode;
}) {
  const { problem, busy, saved } = saving;
  const may = useRights().makes(right);
  return (
    <form noValidate onSubmit={(e) => { e.preventDefault(); if (may && !busy) onSave(); }}>
      <Card title={title}>
        {may ? children : <fieldset className="only-look" disabled>{children}</fieldset>}
        {!may && <Note>You can look at this, but not change it.</Note>}
        {problem && !fields.includes(problem.field ?? '') && <Note tone="bad">{problem.text}{problem.field && ` (${problem.field})`}</Note>}
        {saved && !problem && <Note tone="good">Saved.</Note>}
        <div className="row">
          {may && <Button look="main" type="submit" disabled={busy}>{busy ? 'Saving' : action}</Button>}
          {onCancel && <Button onClick={onCancel}>Cancel</Button>}
        </div>
      </Card>
    </form>
  );
}
