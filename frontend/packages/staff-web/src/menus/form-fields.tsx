import { SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type FormField = Schemas['MenuField'];
export type FormValues = Record<string, string>;
/** A text of a menu or form for staff, who work in the main language. */
export const textOf = (texts?: Schemas['MenuTexts']) => (texts ? texts.en ?? Object.values(texts)[0] ?? '' : '');

const lengthOf = ({ least, most, kind }: FormField) => {
  const signs = kind === 'digits' ? 'digits' : 'signs';
  return least && least === most ? `${least} ${signs}` : least && most ? `${least} to ${most} ${signs}` : least ? `At least ${least} ${signs}` : most ? `At most ${most} ${signs}` : undefined;
};

/** What a payer fills in for a service of a partner. What the partner answers, and what is always the same, is not here. */
export function FormFields({ fields, values, set, problem, skipAmount }: {
  fields: FormField[];
  values: FormValues;
  set: (key: string, value: string) => void;
  problem: (field: string) => string | undefined;
  skipAmount?: boolean;
}) {
  return fields.filter((x) => x.kind !== 'found' && x.kind !== 'fixed' && !(skipAmount && x.use === 'amount')).map((x) => {
    const same = { label: textOf(x.labels) || 'Field without a name', required: x.needed, value: values[x.key] ?? '', problem: problem(`values.${x.key}`), hint: [textOf(x.help), lengthOf(x)].filter(Boolean).join('. ') || undefined };
    if (x.kind === 'list') return <SelectField key={x.key} {...same} onChange={(e) => set(x.key, e.target.value)} options={[{ value: '', name: 'Choose' }, ...(x.choices ?? []).map((c) => ({ value: c.value, name: textOf(c.labels) }))]} />;
    return <TextField key={x.key} {...same} onChange={(e) => set(x.key, e.target.value)} type={x.kind === 'date' ? 'date' : x.kind === 'phone' ? 'tel' : 'text'} inputMode={x.kind === 'digits' ? 'numeric' : x.kind === 'money' ? 'decimal' : undefined} autoComplete="off" maxLength={200} />;
  });
}
/** Only what belongs to the form, without empty ones. */
export const filled = (fields: FormField[], values: FormValues): FormValues =>
  Object.fromEntries(fields.flatMap((x) => (x.kind !== 'found' && x.kind !== 'fixed' && values[x.key]?.trim() ? [[x.key, values[x.key]!.trim()]] : [])));

/** The question before the yes, with what was filled in. */
export const questionOf = (form: Schemas['MenuForm'], values: FormValues, amount: string) => textOf(form.confirm).replace(/\{([^{}]*)\}/g, (_, key: string) => {
  const field = form.fields.find((x) => x.key === key);
  if (key === 'amount' || field?.use === 'amount') return amount;
  const choice = field?.choices?.find((c) => c.value === values[key]);
  return (choice ? textOf(choice.labels) : values[key]) || '…';
});
