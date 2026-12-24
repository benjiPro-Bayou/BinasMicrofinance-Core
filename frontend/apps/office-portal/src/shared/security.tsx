'use client';

import { TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';

export type SecurityRules = Schemas['SecurityRules'];

/** The security rules are one record, and several pages show a part of it. */
export function useSecurity() {
  const loaded = useLoad('security', (signal) => core.GET('/security-settings', { signal }));
  const saving = useSaving();
  const save = async (version: number, rules: SecurityRules) => {
    const body = { version, rules };
    if (await saving.save(body, (header) => core.PUT('/security-settings', { params: { header }, body }))) loaded.again();
  };
  return { loaded, saving, save };
}

/** A whole number. Empty is not a number, and the core refuses it. */
export function NumberField({ label, unit, least, most, value, onChange, hint }: { label: string; unit?: string; least: number; most: number; value: number; onChange: (n: number) => void; hint?: string }) {
  const wrong = !Number.isInteger(value) || value < least || value > most;
  return (
    <TextField label={unit ? `${label}, ${unit}` : label} type="number" inputMode="numeric" min={least} max={most} step={1} required value={Number.isNaN(value) ? '' : value}
      onChange={(e) => onChange(e.target.value === '' ? NaN : Number(e.target.value))} problem={wrong ? `From ${least} to ${most}` : undefined} hint={hint} />
  );
}
