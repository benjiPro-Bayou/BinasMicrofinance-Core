// Two phones, or a phone and the office, can change the same client. What only one of them changed is kept from both.
// Where both changed the same thing in another way, the officer chooses. Nothing is thrown away without a question.
export type Plain = { [key: string]: unknown };
export type Clash = { at: string; mine: unknown; theirs: unknown };

const isPlain = (v: unknown): v is Plain => typeof v === 'object' && v !== null && !Array.isArray(v);
/** The order of the names does not matter, and nothing is the same as an empty one. */
const text = (v: unknown): string => {
  if (Array.isArray(v)) return v.length ? `[${v.map(text).join()}]` : '';
  if (isPlain(v)) { const keys = Object.keys(v).filter((k) => text(v[k]) !== '').sort(); return keys.length ? `{${keys.map((k) => `${k}:${text(v[k])}`).join()}}` : ''; }
  return v === undefined || v === null || v === '' ? '' : JSON.stringify(v);
};
export const same = (a: unknown, b: unknown) => text(a) === text(b);

/** `base` is what the phone saw when the change was made. The office's value stands in the result where there is a clash. */
export function merge(base: Plain, mine: Plain, theirs: Plain, path = ''): { merged: Plain; clashes: Clash[] } {
  const merged: Plain = { ...theirs };
  const clashes: Clash[] = [];
  for (const key of new Set([...Object.keys(base), ...Object.keys(mine), ...Object.keys(theirs)])) {
    const [b, m, t] = [base[key], mine[key], theirs[key]];
    if (same(m, b) || same(m, t)) continue;
    if (same(t, b)) { if (m === undefined) delete merged[key]; else merged[key] = m; continue; }
    if (isPlain(m) && isPlain(t)) {
      const inner = merge(isPlain(b) ? b : {}, m, t, `${path}${key}.`);
      merged[key] = inner.merged;
      clashes.push(...inner.clashes);
      continue;
    }
    clashes.push({ at: `${path}${key}`, mine: m, theirs: t });
  }
  return { merged, clashes };
}
/** Puts the officer's choice in its place. */
export function choose(record: Plain, clash: Clash, mine: boolean): Plain {
  if (!mine) return record;
  const [key = '', ...rest] = clash.at.split('.');
  if (!rest.length) return { ...record, [key]: clash.mine };
  const inner = record[key];
  return { ...record, [key]: choose(isPlain(inner) ? inner : {}, { ...clash, at: rest.join('.') }, mine) };
}
