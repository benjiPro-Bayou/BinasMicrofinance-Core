import { t } from '@binas/languages';
import type { Alias, Complaint, Permission } from './server';
import type { Tone } from './words';

export type About = Complaint['about'];
export const abouts = (): { id: About; label: string }[] => [{ id: 'payment', label: t('A payment') }, { id: 'account', label: t('An account') }, { id: 'loan', label: t('A loan') }, { id: 'fee', label: t('A fee') }, { id: 'person', label: t('A member of staff') }, { id: 'other', label: t('Something else') }];
export const aboutName = (about: About) => abouts().find((a) => a.id === about)?.label ?? '';
export const complaintState = (c: Complaint): [Tone, string] => (c.state === 'answered' ? ['good', t('Answered')] : ['wait', t('We look at it')]);

/** An ID comes with its own name from the country, other papers only with their kind. */
export const paperName = (kind: string) => ({ identity: () => t('ID'), photo: () => t('Photo'), signature: () => t('Signature'), address: () => t('Proof of the address'), income: () => t('Proof of income'), other: () => t('Another paper') } as Record<string, () => string>)[kind]?.() ?? kind;
export const uses = (): Record<Permission['what'], [string, string]> => ({
  offers: [t('Offers'), t('We may send you messages with offers.')],
  bureau: [t('Credit bureau'), t('We may ask about your loans elsewhere when you want a loan.')],
  partners: [t('Partners'), t('Partners may use your data for their own offers.')],
});

export const aliasKind = (k: Alias['kind']) => ({ phone: () => t('Phone number'), name: () => t('Chosen name'), email: () => t('Email'), national_id: () => t('National ID'), merchant: () => t('Merchant number'), qr: () => t('QR code') })[k]();
export const aliasState = (a: Alias): [Tone, string] => (a.state === 'active' ? ['good', t('In use')] : a.state === 'paused' ? ['info', t('Paused')] : ['wait', t('Code missing')]);
