import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const home = '/back-office/shares';
export const moves: Record<Schemas['ShareMove'], string> = { purchase: 'Bought', return: 'Given back', opening: 'From the old system' };
export const dividends: Record<Schemas['DividendStatus'], [name: string, tone: Tone]> = { declared: ['Paid with the next day end', 'wait'], paying: ['Being paid', 'wait'], paid: ['Paid', 'good'], ended: ['Taken back', 'off'] };
export const payouts: Record<Schemas['PayoutStatus'], [name: string, tone: Tone]> = { open: ['Will be paid', 'info'], waits: ['Waits for an account', 'wait'], paid: ['Paid', 'good'] };
