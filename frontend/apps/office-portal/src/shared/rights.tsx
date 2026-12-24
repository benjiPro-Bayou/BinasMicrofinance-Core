'use client';

import { Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';

export type Level = Schemas['RightLevel'];
export type Role = Schemas['Role'];
export type Matrix = Schemas['RoleMatrix'];

export const levels: Record<Level | 'none', string> = { none: 'None', see: 'See', make: 'Make', check: 'Check', both: 'Make + check' };
export const reaches: Record<Role['offices'], string> = { own: 'Own office', below: 'Own office and below', all: 'All offices' };

export const useMatrix = () => useLoad('matrix', (signal) => core.GET('/role-matrix', { signal }));

/** What does not fit together after a change that was saved. */
export function Warnings({ of }: { of?: Schemas['Together'][] }) {
  if (!of?.length) return null;
  return (
    <Note tone="wait">
      Saved, but these rights do not fit together:
      <ul>{of.map((t) => <li key={t.who + t.first + t.second}>{t.who}: “{t.first}” and “{t.second}”. {t.why}</li>)}</ul>
    </Note>
  );
}

/** One cell of the matrix. */
export function LevelField({ label, action, value, changed, disabled, onChange }: {
  label: string; action: Schemas['MatrixAction']; value: Level | 'none'; changed: boolean; disabled: boolean; onChange: (level: Level | 'none') => void;
}) {
  return (
    <select aria-label={label} className={`input level may-${value}${changed ? ' changed' : ''}`} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value as Level | 'none')}>
      {(['none', ...action.levels] as const).map((l) => <option key={l} value={l}>{levels[l]}</option>)}
    </select>
  );
}

export function LevelKey() {
  const words: Record<Level | 'none', string> = { none: 'not allowed', see: 'can look', make: 'can ask for it', check: 'can approve what others made', both: 'both, never the own request' };
  return (
    <ul className="level-key" aria-label="What the levels mean">
      {(Object.keys(words) as (Level | 'none')[]).map((l) => <li key={l}><b className={`level may-${l}`}>{levels[l]}</b> {words[l]}</li>)}
    </ul>
  );
}
