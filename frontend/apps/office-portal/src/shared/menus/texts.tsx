'use client';

import { useState } from 'react';
import { Button, Fields, TextField } from '@binas/ui-web';
import type { Language, Texts } from './words';

/** One text in all languages. The main language is always there, the others when they are asked for. */
export function TextsField({ label, languages, value, onChange, problem, required, most = 300, hint }: {
  label: string; languages: Language[]; value: Texts; onChange: (next: Texts) => void; problem?: string; required?: boolean; most?: number; hint?: string;
}) {
  const [all, setAll] = useState(false);
  const [main, ...others] = languages;
  const ready = others.filter((l) => value[l.language]?.trim()).length;
  const field = (l: Language, first: boolean) => (
    <TextField key={l.language} label={`${label}, ${l.name}`} required={first && required} maxLength={most} autoComplete="off" lang={l.language} value={value[l.language] ?? ''} problem={first ? problem : undefined} hint={first ? hint : undefined}
      onChange={(e) => onChange({ ...value, [l.language]: e.target.value })} />
  );
  return (
    <div className="stack">
      <Fields>{main && field(main, true)}{all && others.map((l) => field(l, false))}</Fields>
      {others.length > 0 && <div className="row"><Button aria-expanded={all} onClick={() => setAll(!all)}>{all ? 'Hide' : 'Show'} other languages of {label.toLowerCase()}, {ready} of {others.length} ready</Button></div>}
    </div>
  );
}
