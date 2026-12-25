'use client';

import { CheckField, Fields, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { rhythm } from '@binas/staff-web/clients/words';

type Schedule = Schemas['GroupSchedule'];
/** The same fields as text, while somebody fills them in. */
export type ScheduleRow = { starts_on: string; time: string; repeats: Schedule['repeats']; every: string; same_weekday: boolean; place: string };
export const newSchedule = (s?: Schedule): ScheduleRow => ({ starts_on: s?.starts_on ?? '', time: s?.time ?? '09:00', repeats: s?.repeats ?? 'week', every: String(s?.every ?? 1), same_weekday: s?.same_weekday ?? false, place: s?.place ?? '' });
export const toSchedule = (r: ScheduleRow): Schedule => ({ starts_on: r.starts_on, time: r.time, repeats: r.repeats, every: Number(r.every) || 1, place: r.place.trim() || undefined, ...(r.repeats === 'month' ? { same_weekday: r.same_weekday } : {}) });

export function ScheduleFields({ value: r, onChange, at }: { value: ScheduleRow; onChange: (next: ScheduleRow) => void; at: (name: string) => string | undefined }) {
  const set = (next: Partial<ScheduleRow>) => onChange({ ...r, ...next });
  return (
    <>
      <Fields>
        <TextField label="First meeting" type="date" required value={r.starts_on} onChange={(e) => set({ starts_on: e.target.value })} problem={at('starts_on')} />
        <TextField label="Time" type="time" required value={r.time} onChange={(e) => set({ time: e.target.value })} problem={at('time')} />
        <SelectField label="Repeats" required value={r.repeats} onChange={(e) => set({ repeats: e.target.value as 'week' })} options={[{ value: 'day', name: 'By days' }, { value: 'week', name: 'By weeks' }, { value: 'month', name: 'By months' }]} />
        <TextField label="Every" type="number" min={1} max={12} required value={r.every} onChange={(e) => set({ every: e.target.value })} problem={at('every')} hint="1 is every one, 2 every second one" />
        <TextField label="Place" maxLength={100} value={r.place} onChange={(e) => set({ place: e.target.value })} problem={at('place')} />
      </Fields>
      {r.repeats === 'month' && <CheckField label="On the same weekday of the month, not on the same date" checked={r.same_weekday} onChange={(e) => set({ same_weekday: e.target.checked })} />}
      {r.starts_on && r.time && <p className="soft">{rhythm(toSchedule(r))}. A meeting on a holiday moves the way the holiday says.</p>}
    </>
  );
}
