import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfKind } from './settings/kinds';

type Request = Schemas['Approval'];

export const states: Record<Request['state'], [string, Tone]> = {
  waiting: ['Waiting', 'wait'], approved: ['Approved', 'good'], rejected: ['Rejected', 'bad'], sent_back: ['Sent back', 'wait'], corrected: ['Corrected', 'off'],
  taken_back: ['Taken back', 'off'], ended: ['Ended without an answer', 'off'],
};
/** What was stopped at once was done before anybody looked. */
export const stateOf = (r: Request): [string, Tone] => r.afterwards ? r.state === 'approved' ? ['Confirmed', 'good'] : r.state === 'rejected' ? ['Not right', 'bad'] : ['Done, check it', 'wait'] : states[r.state];

/** Kinds of work that only make requests. Their page shows the own ones and nothing to check. */
export const ownRequests = (workspace: string) => workspace === 'teller';

/** How the credit committee stands: 1 yes, 1 no, 2 needed. */
export const votesOf = (r: Request) => [`${r.yes.length} yes`, ...(r.votes?.no.length ? [`${r.votes.no.length} no`] : []), ...(r.votes?.abstained.length ? [`${r.votes.abstained.length} without an opinion`] : []), `${r.checkers} needed`].join(', ');

export const some = (n: number, thing: string) => `${n} ${thing}${n === 1 ? '' : 's'}`;

export function waitingFor(since: string, now = Date.now()) {
  const minutes = Math.max(0, Math.floor((now - new Date(since).getTime()) / 60_000));
  return minutes < 60 ? some(minutes, 'minute') : minutes < 48 * 60 ? some(Math.floor(minutes / 60), 'hour') : some(Math.floor(minutes / 1440), 'day');
}

/** Pages with a list, and whether one record has its own page below it. */
const pages: Record<string, [path: string, own?: boolean]> = {
  'organisation.office': ['offices', true], 'organisation.level': ['offices'], 'organisation.employee': ['employees', true], 'organisation.country': ['countries'], 'organisation.country_tax': ['countries'],
  'organisation.currency': ['currencies'], 'organisation.institution': ['currencies'], 'organisation.holiday': ['all-organization/calendar'], 'organisation.fund': ['all-organization/funds'],
  'organisation.payment_type': ['all-organization/payment-types'], 'organisation.setting': ['all-system/configuration'], 'organisation.theme': ['theme'],
  'access.user': ['users', true], 'access.system': ['all-system/other-systems', true], 'access.role': ['roles', true], 'access.matrix': ['roles'], 'access.conflict': ['roles'], 'access.review': ['access-review'], 'access.setting': ['security-settings'],
  'messages.rule': ['message-texts'], 'messages.quiet_hours': ['message-texts'], 'messages.connection': ['all-system/external-services'], 'messages.hook': ['all-system/hooks'],
  'jobs.job': ['jobs'], 'jobs.part': ['jobs'],
  'reports.definition': ['reports', true],
  'imports.file': ['all-organization/bulk-import/files', true], 'imports.money': ['all-organization/bulk-import/files', true],
  'secrets.secret': ['secrets-vault'], 'secrets.key': ['secrets-vault'],
  'setup.step': ['setup-wizard'],
  'partners.partner': ['integrations', true], 'partners.settings': ['integrations', true], 'partners.service': ['integrations', true], 'partners.bank': ['integrations/banks'], 'partners.choice': ['integrations/partner-choice'], 'miniapps.app': ['mini-apps'], 'phoneloans.offer': ['phone-loans'],
  'numbers.format': ['account-numbers'], 'numbers.office_code': ['offices', true],
};

const accounting: Record<string, [path: string, own?: boolean]> = {
  'wallets.cover': ['mobile-wallets'], 'ledger.account': ['chart-of-accounts', true], 'ledger.mapping': ['activity-mappings'], 'ledger.rule': ['accounting-rules'], 'ledger.entry': ['new-entry'], 'ledger.opening': ['opening-balances'],
  'ledger.closing': ['closures'], 'ledger.year': ['closures?tab=year'], 'ledger.suspense': ['suspense', true],
  'provisions.month': ['provisions', true], 'provisions.entry': ['provisions', true], 'provisions.rule': ['provisions'], 'possible.debt': ['possible-debts', true],
  'payments.load': ['prefunded-accounts', true], 'payments.payment': ['partner-payments', true],
};

/** Pages of the branch portal. */
const cash: Record<string, string> = {
  'cash.counter.open': '/teller', 'cash.counter.ask': '/teller/vault-requests', 'cash.counter.return': '/teller/vault-requests', 'cash.counter.give': '/teller/teller-to-teller', 'cash.counter.close': '/teller/end-of-day',
  'cash.drawer.save': '/supervisor/tellers', 'cash.drawer.close': '/supervisor/tellers', 'cash.drawer.assign': '/supervisor/cashiers', 'cash.vault.give': '/supervisor/cashiers',
  'counter.deposit.make': '/teller/deposit', 'counter.withdrawal.make': '/teller/withdrawal', 'counter.transfer.make': '/teller/transfer', 'payments.payment.make': '/teller/other-bank/send', 'payments.cash.give': '/teller/bills/give-back', 'counter.opening.make': '/teller/new-savings', 'counter.loan.make': '/teller/loan-payment',
  'counter.payment.undo': '/teller/reversals', 'counter.cheque.end': '/teller/returned-cheques',
  'cash.vault.bank': '/supervisor/vault', 'cash.vault.count': '/supervisor/vault', 'cash.vault.close_day': '/supervisor/vault',
};
/** Pages of clients and of the compliance office. The page of a client leads on to a group or a center when it is one. */
function placeOfClients(action: string, record: string, fresh?: boolean, kind?: unknown) {
  const client = `/back-office/clients/${record}`;
  const watch = '/compliance/watch-list';
  switch (action) {
    case 'clients.client.register': return '/back-office/clients/new';
    case 'clients.client.save': return `${client}/edit`;
    case 'clients.rule.save': return '/compliance/rules';
    case 'groups.group.save': return fresh ? `/back-office/${kind === 'center' ? 'centers' : 'groups'}/new` : client;
    case 'watch.hit.decide': return `${watch}/${record}`;
    case 'watch.names.use': return `${watch}/files/${record}`;
    case 'watch.list.save': return record && !fresh ? `${watch}/lists/${record}` : `${watch}?tab=lists`;
    default: return client;
  }
}

/** Pages of loans and their applications. The address says which client an answer is about. */
function placeOfLoans(action: string, record: string, fresh?: boolean, address = '') {
  const home = '/back-office/loan-applications';
  if (action === 'loans.rule.save' || action === 'loans.connection.save') return home;
  if (action === 'loans.application.save') return fresh || !record ? `${home}/new` : `${home}/${record}/edit`;
  if (address.endsWith('/payout')) return `${home}/${record}/payout`;
  const loan = address.match(/\/loans\/([^/?]+)/)?.[1];
  if (loan) return `/back-office/loans/${loan}`;
  const client = address.match(/\/facts\/([^/?]+)/)?.[1];
  return client ? `${home}/${record}/facts/${client}` : `${home}/${record}`;
}

/** Pages of statements of banks and partners. For a match by hand, the kind is the account whose lines were chosen. */
function placeOfMatching(action: string, fresh?: boolean, kind?: unknown, address = '') {
  const home = '/accounting/partner-matching';
  if (action === 'matching.match.add') return `${home}/${kind}`;
  const [, of, record] = address.match(/\/matching\/(sources|lines|matches)\/([^/?]+)/) ?? [];
  return !record || fresh && of === 'sources' ? home : `${home}/${of === 'sources' ? '' : `${of}/`}${record}`;
}

/** Pages of accounts and shares. The address names the account, because a transfer also changes the other one. The page of an account leads on to its own kind. */
function placeOfMoney(action: string, record: string, address = '') {
  const [module] = action.split('.');
  const home = module === 'shares' ? '/back-office/shares' : '/back-office/savings';
  if (action.startsWith('accounts.handover')) return '/back-office/unclaimed-money';
  if (address.endsWith('/opening')) return `${home}/new`;
  if (action === 'shares.dividend.declare') return home;
  return `${home}/${address.match(/\/(?:share-)?accounts\/([^/?]+)/)?.[1] ?? record}`;
}

/** Pages of limits and blocks. What is asked for one client stands on the page of the client. */
function placeOfLimits(action: string, record: string, address = '', client?: unknown) {
  if (typeof client === 'string') return `/back-office/clients/${client}`;
  const part = /\/(end|change)$/.test(address) ? record : 'new';
  if (action.startsWith('limits.limit.')) return `/administration/office-limits/${part}`;
  if (action.startsWith('limits.block.')) return `/administration/client-blocks/${part}`;
  return `/administration/${action === 'limits.rule.save' ? 'client-blocks' : 'office-limits'}`;
}

/** Money that goes back, and disputes. A new dispute is opened on the page of its payment, which the kind names. */
function placeOfPartners(action: string, record: string, fresh?: boolean, kind?: unknown, address = '') {
  const home = '/accounting/partner-payments';
  if (action === 'payments.dispute.save') return fresh ? `${home}/${kind}` : `${home}/disputes/${record}`;
  if (/^payments\.(settlement|difference)\./.test(action)) return `/accounting/partner-settlement/${address.match(/\/partners\/([^/?]+)/)?.[1] ?? record}`;
  const came = address.match(/\/partner-arrivals\/([^/?]+)/)?.[1];
  return came ? `${home}/came/${came}` : `${home}/${address.match(/\/partner-payments\/([^/?]+)/)?.[1] ?? record}`;
}

/** Money sent by name: what a teller does with cash is in the branch portal. */
function placeOfRemittances(action: string, record: string, address = '') {
  if (action === 'remittances.sending.make') return '/teller/remittance/send';
  if (action === 'remittances.payout.make') return '/teller/remittance';
  if (action === 'remittances.rule.save') return '/back-office/remittances';
  const id = address.match(/\/remittances\/([^/?]+)/)?.[1] ?? record;
  return `/${action === 'remittances.release.save' ? 'back-office/remittances' : 'teller/remittance'}/${id}`;
}

/** Pages of the compliance office: alerts, cases, ratios and reports for the authority. */
function placeOfCompliance(action: string, record: string, address = '') {
  const [module, thing] = action.split('.');
  if (module === 'authority') return `/compliance/${thing === 'ratio' ? 'limits-and-ratios' : thing === 'form' ? 'reports/forms' : 'reports'}/${record}`;
  if (thing === 'rule') return '/compliance/rules';
  if (action === 'monitoring.case.open') return '/compliance/cases/new';
  if (thing === 'payment') return '/compliance/cases';
  const id = address.match(/\/(?:alerts|cases|large-cash)\/([^/?]+)/)?.[1] ?? record;
  return `/compliance/cases/${thing === 'alert' ? 'alerts/' : thing === 'large' ? 'large-cash/' : ''}${id}`;
}

/** Phones of clients. Everybody at a branch works with the phone of one client, and the head office with all of them. */
function placeOfPhones(action: string, record: string, address = '') {
  const id = (word: string) => address.match(new RegExp(`/${word}/([^/?]+)`))?.[1] ?? record;
  if (action === 'devices.access.reset') return `/back-office/clients/${id('clients')}`;
  if (action.startsWith('devices.registration.')) return `/back-office/clients/phones/${id('phone-registrations')}`;
  return `/administration/client-phones${action === 'devices.phone.block' ? `/${id('client-phones')}` : ''}`;
}

/** An alias is given on the page of its client, and has its own page after that. Extra numbers stand with their account. */
function placeOfAliases(action: string, record: string, fresh?: boolean, address = '', client?: unknown) {
  if (action === 'aliases.rule.save') return '/administration/alias';
  const account = address.match(/\/accounts\/([^/?]+)/)?.[1];
  if (action === 'aliases.extra.save') return `/back-office/savings${account ? `/${account}` : ''}`;
  return fresh && typeof client === 'string' ? `/back-office/clients/${client}` : `/back-office/clients/aliases/${address.match(/\/aliases\/([^/?]+)/)?.[1] ?? record}`;
}

/** Where the maker made a request, to correct it there. */
export function placeOf(action: string, record?: string, fresh?: boolean, kind?: unknown, address?: string, client?: unknown) {
  if (action === 'clients.officer.change') return '/branch-manager/move-clients';
  if (action.startsWith('complaints.')) return `/back-office/complaints${action === 'complaints.rule.save' ? '' : `/${record}`}`;
  if (action.startsWith('requests.')) return `/back-office/app-requests/${address?.match(/\/client-requests\/([^/?]+)/)?.[1] ?? record}`;
  if (action === 'menus.menu.save') return `/administration/all-system/menus/${address?.match(/\/menus\/([^/?]+)/)?.[1] ?? ''}`;
  if (action === 'menus.form.save') return `/administration/all-system/forms/${fresh || !record ? 'new' : record}`;
  if (action.startsWith('aliases.')) return placeOfAliases(action, record ?? '', fresh, address, client);
  if (action.startsWith('bulk.')) return `/back-office/bulk-notifications${action.startsWith('bulk.automatic.') ? '?tab=automatic' : action === 'bulk.rule.save' ? '?tab=rule' : ''}`;
  if (action.startsWith('field.')) return /^field\.(rule|phone)\./.test(action) ? '/administration/field-phones' : '/back-office/field-work';
  if (action === 'paying.rule.save') return '/administration/client-phones';
  if (action.startsWith('devices.')) return placeOfPhones(action, record ?? '', address);
  if (action.startsWith('deaths.')) return `/back-office/deaths/${address?.endsWith('/record') ? 'new' : record}`;
  if (/^(monitoring|authority)\./.test(action)) return placeOfCompliance(action, fresh ? 'new' : record ?? '', address);
  if (action.startsWith('recovery.')) return `/back-office/late-loans${action === 'recovery.rule.save' ? '' : `/${address?.match(/\/late-loans\/([^/?]+)/)?.[1] ?? record}`}`;
  if (action === 'committee.meeting.save') return '/branch-manager/committee';
  if (action.startsWith('limits.')) return placeOfLimits(action, record ?? '', address, client);
  if (/^(clients|groups|collateral|surveys|watch)\./.test(action)) {
    const place = placeOfClients(action, record ?? '', fresh, kind);
    return address?.includes('/extra-fields/') ? place.replace(/\/edit$/, '') : place;
  }
  if (action === 'reports.schedule.save') return `/back-office/reports/by-time/${fresh || !record ? 'new' : record}`;
  if (action === 'reports.large.ask') return `/accounting/all-reports/${address?.match(/\/reports\/([^/?]+)/)?.[1] ?? ''}`;
  if (action.startsWith('loans.')) return placeOfLoans(action, record ?? '', fresh, address);
  if (action.startsWith('matching.')) return placeOfMatching(action, fresh, kind, address);
  if (/^(accounts|shares)\./.test(action)) return placeOfMoney(action, record ?? '', address);
  if (action.startsWith('products.') && typeof kind === 'string') return `${placeOfKind(kind)}/${fresh || !record ? 'new' : record}`;
  if (action === 'possible.debt.save' && fresh) return '/accounting/possible-debts/new';
  if (action === 'partners.partner.save' && fresh) return '/administration/integrations/new';
  if (action === 'ledger.entry.reverse') return '/accounting/entries';
  if (action === 'counter.payment.undo' || action === 'counter.cheque.end') return `${cash[action]}/${address?.match(/\/(?:payments|cheques)\/([^/?]+)/)?.[1] ?? record ?? ''}`;
  if (action.startsWith('remittances.')) return placeOfRemittances(action, record ?? '', address);
  if (action === 'payments.payment.make' && address?.endsWith('/bills/payments')) return `/teller/bills/${kind === 'visitor' ? 'cash' : 'pay'}`;
  if (/^payments\.(return|dispute|settlement|difference)\./.test(action)) return placeOfPartners(action, record ?? '', fresh, kind, address);
  if (cash[action]) return `${cash[action]}${action === 'cash.drawer.save' && record && !fresh ? `/${record}` : ''}`;
  const name = action.split('.').slice(0, 2).join('.');
  const [path, own] = accounting[name] ?? pages[name] ?? ['maker-and-checker'];
  return `/${name in accounting ? 'accounting' : 'administration'}/${path}${own && record && !fresh ? `/${record}` : ''}`;
}
