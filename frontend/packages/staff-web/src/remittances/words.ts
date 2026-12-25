import type { Schemas } from '@binas/api-client';
import type { Tone } from '@binas/ui-web';

export type Remittance = Schemas['Remittance'];

/** How far one is, for a person. */
export function progress(r: Remittance): [name: string, tone: Tone] {
  if (r.state === 'paid') return ['Paid', 'good'];
  if (r.state === 'returned') return ['Given back', 'off'];
  if (r.held) return ['Head office looks at it', 'wait'];
  return r.over ? ['Time is over', 'bad'] : ['Ready to pay', 'wait'];
}
