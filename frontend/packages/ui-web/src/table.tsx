'use client';

import type { ReactNode } from 'react';
import { Button } from './parts';

export type Column<Row> = {
  name: string;
  /** Numbers and amounts stand on the right. */
  right?: boolean;
  cell: (row: Row) => ReactNode;
};

type Props<Row> = {
  label: string;
  columns: Column<Row>[];
  /** Nothing yet: the list is loading. */
  rows?: Row[];
  rowKey: (row: Row) => string;
  empty?: ReactNode;
  problem?: ReactNode;
  total?: ReactNode[];
};

/** A list. On a phone every row becomes a card whose title is the first column. */
export function Table<Row>({ label, columns, rows, rowKey, empty = 'Nothing here yet.', problem, total }: Props<Row>) {
  const message = problem ?? (rows?.length === 0 ? empty : undefined);
  return (
    <div className="table-box">
      <table className="table" aria-label={label} aria-busy={!rows && !problem}>
        <thead>
          <tr>{columns.map((c, i) => <th key={i} scope="col" className={c.right ? 'right' : undefined}>{c.name || <span className="vh">Actions</span>}</th>)}</tr>
        </thead>
        <tbody>
          {message !== undefined && <tr><td className="table-message" colSpan={columns.length} role={problem ? 'alert' : undefined}>{message}</td></tr>}
          {message === undefined && !rows && [1, 2, 3].map((n) => (
            <tr key={n} aria-hidden>{columns.map((_, i) => <td key={i}><span className="loading-line" /></td>)}</tr>
          ))}
          {message === undefined && rows?.map((row) => (
            <tr key={rowKey(row)}>
              {columns.map((c, i) => i === 0
                ? <th key={i} scope="row">{c.cell(row)}</th>
                : <td key={i} data-name={c.name} className={c.right ? 'right' : undefined}>{c.cell(row)}</td>)}
            </tr>
          ))}
        </tbody>
        {total && rows && rows.length > 0 && (
          <tfoot><tr>{total.map((t, i) => i === 0 ? <th key={i} scope="row">{t}</th> : <td key={i} data-name={columns[i]?.name} className={columns[i]?.right ? 'right' : undefined}>{t}</td>)}</tr></tfoot>
        )}
      </table>
    </div>
  );
}

/** Long lists are never counted to the end and have no page numbers. */
export function Pager({ from, shown, count, thing, onPrevious, onNext }: {
  from: number;
  shown: number;
  /** Nothing when there are more than 1,000. */
  count?: number;
  thing: string;
  onPrevious?: () => void;
  onNext?: () => void;
}) {
  return (
    <div className="pager">
      <span aria-live="polite">{shown === 0 ? `No ${thing}` : `${from} to ${from + shown - 1} of ${count ?? 'more than 1,000'} ${thing}`}</span>
      <div className="row">
        <Button disabled={!onPrevious} onClick={onPrevious}>Previous</Button>
        <Button disabled={!onNext} onClick={onNext}>Next</Button>
      </div>
    </div>
  );
}
