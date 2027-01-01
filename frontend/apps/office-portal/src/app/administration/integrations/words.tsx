import { Chip, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Partner = Schemas['Partner'];
export type Settings = Schemas['PartnerSettings'];
export type Service = Schemas['PartnerService'];
export type Bank = Schemas['Bank'];

export const home = '/administration/integrations';
export const named = <T extends string>(rows: Record<T, string>) => (Object.keys(rows) as T[]).map((value) => ({ value, name: rows[value] }));

export const types: Record<Partner['type'], string> = {
  bank: 'Bank', national_switch: 'National switch', payment_gateway: 'Payment gateway', mobile_money: 'Mobile money', biller: 'Biller', card: 'Card', money_transfer: 'Money transfer', government: 'Government', other: 'Other',
};
/** Seen from the account of our client. */
export const directions: Record<Schemas['PartnerDirection'], string> = { debit: 'Debit only', credit: 'Credit only', both: 'Debit and credit', none: 'No money moves' };
export const settlements: Record<Schemas['PartnerSettlement'], string> = { with_partner: 'Prefunded with partner', with_us: 'Prefunded with us', net: 'Net settlement', each: 'Each payment' };
export const connections: Record<Schemas['PartnerConnectionType'], string> = {
  json: 'Web service, JSON', xml: 'Web service, XML', iso20022: 'ISO 20022 messages', iso8583: 'ISO 8583 card messages', files: 'Files by SFTP', simulator: 'Played by us, for tests',
};
export const signIns: Record<Schemas['PartnerSignIn'], string> = { certificate: 'Certificate', key: 'API key', password: 'User and password', oauth2: 'OAuth 2', none: 'None' };
export const services: Record<Service['service'], string> = {
  name_check: 'Check receiver name', send: 'Send money', receive: 'Receive money', ask_payment: 'Ask for payment', qr: 'QR payment', bill: 'Bill payment', status: 'Payment status', reverse: 'Return a payment', balance: 'Balance with partner', statement: 'Statement of partner',
  alias_find: 'Find an alias', alias_add: 'Add an alias', alias_change: 'Change an alias', alias_remove: 'Remove an alias', alias_move: 'Take an alias over',
};
/** The ways money can go in each service. The first one is taken for a new one. */
export const ways: Record<Service['service'], Service['direction'][]> = {
  name_check: ['none'], send: ['debit'], receive: ['credit'], ask_payment: ['credit'], qr: ['both', 'debit', 'credit'], bill: ['debit'], status: ['none'], reverse: ['none'], balance: ['none'], statement: ['none'],
  alias_find: ['none'], alias_add: ['none'], alias_change: ['none'], alias_remove: ['none'], alias_move: ['none'],
};
export const channels: Partial<Record<Schemas['PayChannel'], string>> = { app: 'Client app', web: 'Online banking', teller: 'Teller', field: 'Field officer', agent: 'Agent', standing: 'Standing orders' };
export const uses: Record<Schemas['PartnerAccountName'], string> = {
  clearing_out: 'Clearing, money out', clearing_in: 'Clearing, money in', with_partner: 'Prefunded with partner', partner_deposit: 'Partner deposit', bank: 'Settlement bank account', fee_income: 'Fee income',
  commission_income: 'Commission income', commission_cost: 'Commission cost', partner_to_pay: 'Partner, to pay', tax_to_pay: 'Tax to pay', differences: 'Differences',
};
export const useKinds: Record<Schemas['PartnerAccountName'], Schemas['LedgerKind'][]> = {
  clearing_out: ['liability'], clearing_in: ['asset'], with_partner: ['asset'], partner_deposit: ['liability'], bank: ['asset'], fee_income: ['income'], commission_income: ['income'], commission_cost: ['expense'], partner_to_pay: ['liability'],
  tax_to_pay: ['liability'], differences: ['asset', 'liability'],
};
export const ours: Record<Schemas['PartnerOurField'], string> = {
  reference: 'Reference', first_reference: 'Reference of the first payment', partner_reference: 'Reference of the partner', amount: 'Amount', currency: 'Currency', fee: 'Fee', from_number: 'From account', from_name: 'Name of the sender',
  to_number: 'Receiver account', to_name: 'Name of the receiver', to_alias: 'Receiver alias', alias_kind: 'Kind of alias', to_bank: 'Receiver bank', note: 'Note', time: 'Time', date: 'Date', service: 'Service', bill_number: 'Customer number', bill_reference: 'Bill number', extra: 'Extra fields of a form',
};
export const changes: Record<Schemas['PartnerFieldChange'], string> = {
  none: 'None', decimals: 'Always with decimals', no_point: 'Without the point', upper: 'Capital letters', digits: 'Digits only', date_compact: 'Date without dashes', time_compact: 'Time without signs',
};
export const reads: Record<Schemas['PartnerRead']['what'], string> = {
  code: 'Answer code', partner_reference: 'Reference of the partner', name: 'Name of the receiver', bank: 'Code of the receiver bank', number: 'Receiver account', amount: 'Amount', due_on: 'Due date', balance: 'Balance', token: 'Token', text: 'Text for us',
};
export const results: Record<Schemas['PartnerAnswer']['result'], string> = { paid: 'Paid', failed: 'Failed', unknown: 'Unknown, we ask again' };
export const missing: Record<Schemas['PartnerFull']['missing'][number], string> = {
  contract: 'The first day of the contract', settings: 'All settings', address: 'The test address and the live address', services: 'A service that moves money', accounts: 'Ledger accounts that these payments need', codes: 'The answer code that means paid, for each service that moves money',
};
export const bankKinds: Record<Bank['kind'], string> = { bank: 'Bank', wallet: 'Wallet', microfinance: 'Microfinance institution' };
export const signs: Record<Schemas['NumberSigns'], string> = { digits: 'Digits only', letters_and_digits: 'Letters and digits' };
export const checkDigits: Record<Schemas['BankCheckDigit'], string> = { none: 'None', luhn: 'Luhn', mod97: 'Mod 97' };
export const lengthOf = (b: { number_least: number; number_most: number }) => (b.number_least === b.number_most ? `${b.number_least}` : `${b.number_least} to ${b.number_most}`);

/** What a partner begins with. Nobody has to use these values; they only save typing. */
export const begin = (currency: string): Settings => ({
  connection: { type: 'json', joined: 'direct', test_address: '', live_address: '', sign_in: 'certificate', wait_seconds: 30, check_tries: 2, allowed_addresses: [], signed: true },
  services: [], money: { currency, out: 'net', in: 'net', largest_open: '0', settle_at: ['16:00'], accounts: [] },
  limits: { least: '1', most: '0', client_day: '0', partner_day: '0', from: '00:00', until: '23:59', stop_after: 10 },
  fees: { steps: [], payer: 'sender', if_failed: 'give_back', tax_percent: '0', commission_percent: '0', commission_kept: false },
  access: { may: [], requests_a_minute: 60 },
});

export const states: Record<Partner['state'], [string, Tone]> = { set_up: ['Being set up', 'off'], waits_for_start: ['Waits for its start', 'wait'], on: ['Working', 'good'], stopped: ['Stopped', 'bad'] };

export function StateChip({ of: p }: { of: Partner }) {
  const [name, tone] = states[p.state];
  return p.state === 'on' && p.services_stopped.length ? <Chip tone="bad">Partly stopped</Chip> : <Chip tone={tone}>{name}</Chip>;
}
