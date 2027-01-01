import type { Menu, MenuShown } from '@binas/client-parts';
import { t } from '@binas/languages';

/** Every page that the menu of online banking can have, with its address and its own name. The menu builder decides which of them a client sees. */
export const screens: Record<string, { path: string; name: () => string }> = {
  accounts: { path: '/accounts', name: () => t('My accounts') }, activity: { path: '/activity', name: () => t('Activity') }, statement: { path: '/statements', name: () => t('Statements') }, year: { path: '/year', name: () => t('For the tax office') }, charges: { path: '/charges', name: () => t('Charges') }, budgets: { path: '/budgets', name: () => t('Budget') }, cards: { path: '/cards', name: () => t('How accounts show') },
  'send-here': { path: '/send', name: () => t('To a person') }, 'send-own': { path: '/send/own', name: () => t('Between my accounts') }, 'send-bank': { path: '/send/bank', name: () => t('To another bank') }, repeating: { path: '/repeating', name: () => t('Repeating payments') }, receivers: { path: '/receivers', name: () => t('People I pay again') }, payments: { path: '/payments', name: () => t('My payments') }, alias: { path: '/alias', name: () => t('My short names') },
  bills: { path: '/bills', name: () => t('Bills and airtime') }, 'mini-apps': { path: '/mini-apps', name: () => t('Mini apps') },
  loan: { path: '/loans', name: () => t('My loans') }, 'phone-loans': { path: '/quick-loans', name: () => t('Loans at once') }, guarantees: { path: '/guarantees', name: () => t('Guarantees') },
  'loan-apply': { path: '/apply/loan', name: () => t('Ask for a loan') }, 'loan-calculator': { path: '/calculator', name: () => t('What a loan costs') }, 'savings-new': { path: '/apply/savings', name: () => t('New savings account') }, 'deposit-new': { path: '/apply/deposit', name: () => t('New deposit') }, shares: { path: '/apply/shares', name: () => t('Buy shares') }, wallet: { path: '/wallet', name: () => t('Mobile wallet') }, applications: { path: '/requests', name: () => t('My requests') },
  messages: { path: '/messages', name: () => t('Messages') }, surveys: { path: '/surveys', name: () => t('Questions to you') }, complaints: { path: '/help', name: () => t('Help') }, branches: { path: '/branches', name: () => t('Branches') },
  'my-data': { path: '/my-data', name: () => t('My data') }, phones: { path: '/phones', name: () => t('My phones') },
};
const groups = (): Record<string, string> => ({ Accounts: t('Accounts'), Transfers: t('Transfers'), Bills: t('Bills'), Loans: t('Loans'), Apply: t('Apply'), 'Messages and help': t('Messages and help'), 'My details': t('My details') });
/** As the menus of the system name the pages. Only what the institution wrote itself is shown as it is. */
export const given: Record<string, string> = {
  accounts: 'My accounts', activity: 'Activity', statement: 'Statements', year: 'For the tax office', charges: 'Charges', budgets: 'Budgets', cards: 'How accounts show', 'send-here': 'To a person', 'send-own': 'Between own accounts', 'send-bank': 'To another bank', repeating: 'Repeating payments', receivers: 'People I pay again', payments: 'My payments', alias: 'Short names and QR code',
  bills: 'Bills and airtime', 'mini-apps': 'Mini apps', loan: 'My loans', 'phone-loans': 'Loans at once', guarantees: 'Guarantees', 'loan-apply': 'Ask for a loan', 'loan-calculator': 'Loan calculator', 'savings-new': 'New savings', 'deposit-new': 'New deposit', shares: 'Shares', wallet: 'Mobile wallet', applications: 'My requests',
  messages: 'Messages', surveys: 'Surveys', complaints: 'Help and complaints', branches: 'Branches', 'my-data': 'My data', phones: 'My phones',
};

export type Entry = { key: string; name: string; help?: string; icon: string; path?: string; /** Another site, in a new tab. */ link?: string; off?: string };
export type Group = Entry & { items: Entry[] };

const entry = (x: MenuShown): Entry => {
  const s = x.screen ? screens[x.screen] : undefined;
  return { key: x.key, name: s && x.name === given[x.screen!] ? s.name() : x.name, help: x.help, icon: x.icon, path: s?.path ?? (x.form_id ? `/bills/form/${x.form_id}` : undefined), link: x.link, off: x.off };
};
const flat = (x: MenuShown): Entry[] => (x.items ? x.items.flatMap(flat) : [entry(x)]).filter((e) => e.path || e.link);
/** The menu as it stands on the left. What lies deeper than two steps comes up to the second. */
export const grouped = (m: Menu): Group[] => m.items.map((x) => ({ ...entry(x), name: groups()[x.name] ?? entry(x).name, items: flat(x) })).filter((g) => g.items.length > 0);

/** Whether a page is open to this client: it stands in the menu, or it is one that always is. */
export function allowed(m: Menu | undefined, path: string): boolean {
  if (!m || path === '/' || path.startsWith('/profile')) return true;
  const all = m.items.flatMap(flat);
  const has = (p: string) => all.some((e) => e.path === p && !e.off);
  if (path.startsWith('/accounts/') || path.startsWith('/loans/')) return has('/accounts') || has('/loans');
  if (path.startsWith('/payments/')) return true; // the receipt of what was just paid
  if (path.startsWith('/bills/form/')) return has(path) || has('/bills');
  if (path.startsWith('/apply/product/')) return ['/apply/loan', '/apply/savings', '/apply/deposit', '/apply/shares'].some(has);
  const own = Object.values(screens).map((s) => s.path).filter((p) => path === p || path.startsWith(`${p}/`)).sort((a, b) => b.length - a.length)[0];
  return !!own && has(own);
}
