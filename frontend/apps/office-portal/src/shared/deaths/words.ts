import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const home = '/back-office/deaths';
export type Full = Schemas['DeathFull'];
export type Payer = Schemas['DeathPayer'];
export type Known = { d: Full; done: () => void };

export const states: Record<Schemas['DeathState'], [string, Tone]> = { open: ['Something is left to do', 'wait'], finished: ['Finished', 'good'], withdrawn: ['Was a mistake', 'off'] };
export const payers: Record<Payer, string> = { insurer: 'The insurer', guarantor: 'A guarantor', family: 'The family', savings: 'The savings of the client' };
export const payerChoices = Object.entries(payers).map(([value, name]) => ({ value, name }));

/** What a loan waits for. */
export function stateOfLoan({ loan, payer, claim }: Full['loans'][number]): [string, Tone] {
  if (loan.status !== 'active') return ['Nothing is left', 'good'];
  if (claim?.state === 'asked') return ['Waits for the insurer', 'wait'];
  return payer ? [`${payers[payer]} pays`, 'info'] : ['Say who pays', 'bad'];
}
