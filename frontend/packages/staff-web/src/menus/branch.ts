import {
  ArrowDownToLine, CalendarRange, Coins, FileChartColumn, History, House, Inbox, Monitor, Moon, TriangleAlert, Vault,
} from 'lucide-react';
import type { Workspace } from '@binas/ui-web';

/** The approved menus of the branch portal. `waits` says what brings a page; the piece that builds the page takes it away. */
const loans = 'Loans';
const [bills, salaries, companies, exchange] = ['Payments to partners', 'Salaries', 'Companies', 'Currency exchange'];

export const branch: Workspace[] = [
  { id: 'teller', name: 'Teller', work: 'cash.counter.open', color: '#0C5A94', sections: [
    { name: 'My drawer', icon: House, pages: [
      { name: 'My drawer', path: '/teller' },
    ] },
    { name: 'Counter', icon: ArrowDownToLine, pages: [
      { name: 'Deposit', path: '/teller/deposit', sees: ['counter.deposit.make'] },
      { name: 'Withdrawal', path: '/teller/withdrawal', sees: ['counter.withdrawal.make'] },
      { name: 'Loan payment', path: '/teller/loan-payment', sees: ['counter.loan.make'] },
      { name: 'Collection sheets', path: '/teller/collection-sheets', sees: ['collections.sheet.receive'] },
      { name: 'Transfer', path: '/teller/transfer', sees: ['counter.transfer.make'] },
      { name: 'To another bank', path: '/teller/other-bank', sees: ['payments.payment.view'] },
      { name: 'Bills', path: '/teller/bills', waits: bills },
      { name: 'Exchange', path: '/teller/exchange', waits: exchange },
      { name: 'Cash salary', path: '/teller/cash-salary', waits: salaries },
      { name: 'Remittance', path: '/teller/remittance', sees: ['remittances.remittance.view'] },
      { name: 'New savings', path: '/teller/new-savings', sees: ['counter.opening.make'] },
    ] },
    { name: 'Cash', icon: Coins, pages: [
      { name: 'Cash count', path: '/teller/cash-count', sees: ['cash.counter.view'] },
      { name: 'To accept', path: '/teller/to-accept', sees: ['cash.counter.view'] },
      { name: 'Vault requests', path: '/teller/vault-requests', sees: ['cash.counter.view'] },
      { name: 'Teller to teller', path: '/teller/teller-to-teller', sees: ['cash.counter.view'] },
    ] },
    { name: 'Transactions', icon: History, pages: [
      { name: 'Transactions', path: '/teller/transactions', sees: ['counter.payment.view'] },
      { name: 'Reversals', path: '/teller/reversals', sees: ['counter.payment.undo'] },
      { name: 'Returned cheques', path: '/teller/returned-cheques', sees: ['counter.cheque.view'] },
    ] },
    { name: 'My requests', icon: Inbox, pages: [
      { name: 'My requests', path: '/teller/to-check' },
    ] },
    { name: 'End of day', icon: Moon, pages: [
      { name: 'End of day', path: '/teller/end-of-day', sees: ['cash.counter.view'] },
    ] },
  ] },
  { id: 'supervisor', name: 'Supervisor', work: 'cash.vault.give', color: '#0C5A94', sections: [
    { name: 'To check', icon: Inbox, pages: [
      { name: 'To check', path: '/supervisor/to-check' },
    ] },
    { name: 'Tellers', icon: Monitor, pages: [
      { name: 'Tellers', path: '/supervisor/tellers', sees: ['cash.drawer.view'] },
      { name: 'Payments', path: '/supervisor/payments', sees: ['counter.payment.view'] },
      { name: 'Small withdrawals', path: '/supervisor/small-withdrawals', sees: ['counter.unchecked.view'] },
    ] },
    { name: 'Cashiers', icon: CalendarRange, pages: [
      { name: 'Cashiers', path: '/supervisor/cashiers', sees: ['cash.drawer.view'] },
    ] },
    { name: 'Vault', icon: Vault, pages: [
      { name: 'Vault', path: '/supervisor/vault', sees: ['cash.vault.view'] },
      { name: 'Cash book', path: '/supervisor/cash-book', sees: ['cash.vault.view'] },
    ] },
    { name: 'Reports', icon: FileChartColumn, pages: [
      { name: 'Reports', path: '/supervisor/reports', sees: ['reports.report.view'] },
    ] },
  ] },
  { id: 'branch-manager', name: 'Branch manager', work: 'committee.meeting.save', color: '#1E3A8A', sections: [
    { name: 'Home', icon: House, pages: [
      { name: 'Home', path: '/branch-manager' },
    ] },
    { name: 'Approvals', icon: Inbox, pages: [
      { name: 'All', path: '/branch-manager/to-check' },
      { name: 'Clients', path: '/branch-manager/clients', sees: ['clients.client.view'] },
      { name: 'Loans', path: '/branch-manager/loans', sees: ['loans.application.view'] },
      { name: 'Payouts', path: '/branch-manager/payouts', sees: ['loans.account.view'] },
      { name: 'New terms', path: '/branch-manager/new-terms', sees: ['loans.account.view'] },
      { name: 'Committee', path: '/branch-manager/committee', sees: ['committee.meeting.view'] },
      { name: 'Exchange', path: '/branch-manager/exchange', waits: exchange },
      { name: 'Companies', path: '/branch-manager/companies', waits: companies },
    ] },
    { name: 'Portfolio', icon: TriangleAlert, pages: [
      { name: 'Portfolio at risk', path: '/branch-manager/portfolio-at-risk', sees: ['loans.account.view'] },
      { name: 'Loan officers', path: '/branch-manager/loan-officers', sees: ['clients.officer.view'] },
      { name: 'Move clients', path: '/branch-manager/move-clients', sees: ['clients.officer.view'] },
    ] },
    { name: 'Branch', icon: Vault, pages: [
      { name: 'Branch cash', path: '/branch-manager/branch-cash', sees: ['cash.vault.view'] },
      { name: 'Small withdrawals', path: '/branch-manager/small-withdrawals', sees: ['counter.unchecked.view'] },
      { name: 'Limits and blocks', path: '/branch-manager/limits-and-blocks', sees: ['limits.limit.view'] },
    ] },
    { name: 'Reports', icon: FileChartColumn, pages: [
      { name: 'Reports', path: '/branch-manager/reports', sees: ['reports.report.view'] },
    ] },
  ] },
];
