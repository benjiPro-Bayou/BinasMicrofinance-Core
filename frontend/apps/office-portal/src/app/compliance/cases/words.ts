import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const home = '/compliance/cases';
export type RuleKind = Schemas['MonitoringRuleKind'];

export const rules: Record<RuleKind, string> = {
  unusual: 'Far more than usual', many_small: 'Many small cash deposits', in_and_out: 'Money comes in and leaves at once', slept: 'An account that slept is used', large_cash: 'Large cash on one day',
  hold_new: 'Much money leaves a new client', hold_fast: 'Money that just came leaves', hold_slept: 'An account that slept is used', hold_sent: 'Money sent by name is fetched soon',
};
export const alertRules: RuleKind[] = ['unusual', 'many_small', 'in_and_out', 'slept'];

export const choices: Record<Schemas['CaseChoice'], string> = {
  nothing: 'Nothing wrong, close it', papers: 'Ask the client for papers', risk: 'Higher risk level', block: 'Block money out', report: 'Report to the authority',
};
export const events: Record<Schemas['CaseEvent']['what'], string> = { opened: 'Opened', alert: 'An alert came to it', note: 'Note', passed: 'Given to somebody else', decided: 'Decided', receipt: 'The authority has the report' };
export const payments: Record<string, string> = { deposit: 'Cash in', withdrawal: 'Cash out', transfer: 'Transfer', remittance: 'Money sent by name', loan_payment: 'Loan payment' };
export const paymentName = (kind: string) => payments[kind] ?? `${kind.charAt(0).toUpperCase()}${kind.slice(1).replaceAll('_', ' ')}`;
export const missing: Record<Schemas['LargeCashFull']['missing'][number], string> = { identity: 'the ID', address: 'the address', phone: 'the phone number' };

type Waiting = { late?: boolean; waits?: Schemas['Waits'] };
const open = (x: Waiting): [string, Tone] => (x.waits ? ['Answer waits', 'wait'] : x.late ? ['Late', 'bad'] : ['Open', 'wait']);
export const alertState = (a: Schemas['Alert']): [string, Tone] => (a.state === 'open' ? open(a) : a.state === 'case' ? ['In a case', 'info'] : ['Nothing wrong', 'good']);
export const caseState = (c: Schemas['Case']): [string, Tone] => (c.state === 'closed' ? ['Closed', 'good'] : c.state === 'reporting' && !c.waits ? [c.late ? 'Report is late' : 'Report to send', c.late ? 'bad' : 'wait'] : open(c));
export const heldState = (p: Schemas['HeldPayment']): [string, Tone] => (p.state === 'waiting' ? open(p) : ({ let_go: ['Let go', 'good'], used: ['Let go and paid', 'good'], refused: ['Refused', 'bad'], over: ['No answer in time', 'off'] } as const)[p.state] as [string, Tone]);
export const largeState = (l: Schemas['LargeCash']): [string, Tone] => (l.state === 'sent' ? ['Sent', 'good'] : l.state === 'dropped' ? ['Not needed', 'off'] : l.state === 'ready' && !l.waits ? [l.late ? 'To send, late' : 'To send', l.late ? 'bad' : 'wait'] : open(l));
export const options = <T extends string>(of: Record<T, string>, only?: T[]) => (only ?? (Object.keys(of) as T[])).map((value) => ({ value, name: of[value] }));
