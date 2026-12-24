import {
  ArrowLeftRight, Banknote, BookOpen, Building, Building2, CalendarCheck, FileChartColumn, Gauge, GitCompare, HandCoins, House, Inbox, ListTree, Package, PiggyBank, Plug, Settings, Shield, ShieldAlert, UserCog, Users,
} from 'lucide-react';
import type { Workspace } from '@binas/ui-web';

/** The approved menus of the office portal. `waits` names the piece of the plan that brings a page; the piece takes it away. */
const later = 'a later stage';

export const menus: Workspace[] = [
  { id: 'back-office', name: 'Back office', color: '#1D4ED8', sections: [
    { name: 'Home', icon: House, pages: [
      { name: 'Home', path: '/back-office', sees: ['reports.report.view'] },
    ] },
    { name: 'Clients', icon: Users, pages: [
      { name: 'Clients', path: '/back-office/clients', waits: later },
      { name: 'Groups', path: '/back-office/groups', waits: later },
      { name: 'Centers', path: '/back-office/centers', waits: later },
      { name: 'Complaints', path: '/back-office/complaints', waits: later },
      { name: 'Bulk notifications', path: '/back-office/bulk-notifications', waits: later },
    ] },
    { name: 'Loans', icon: HandCoins, pages: [
      { name: 'Loans', path: '/back-office/loans', waits: later },
      { name: 'Collection sheets', path: '/back-office/collection-sheets', waits: later },
      { name: 'Late loans', path: '/back-office/late-loans', waits: later },
      { name: 'Loan origination', path: '/back-office/loan-origination', waits: later },
      { name: 'Loan calculator', path: '/back-office/loan-calculator', waits: later },
    ] },
    { name: 'Savings', icon: PiggyBank, pages: [
      { name: 'Savings', path: '/back-office/savings', waits: later },
      { name: 'Fixed deposits', path: '/back-office/fixed-deposits', waits: later },
      { name: 'Recurring deposits', path: '/back-office/recurring-deposits', waits: later },
      { name: 'Shares', path: '/back-office/shares', waits: later },
    ] },
    { name: 'Payments', icon: ArrowLeftRight, pages: [
      { name: 'Transfers', path: '/back-office/transfers', waits: later },
      { name: 'Standing instructions', path: '/back-office/standing-instructions', waits: later },
      { name: 'Remittances', path: '/back-office/remittances', waits: later },
      { name: 'Currency exchange', path: '/back-office/currency-exchange', waits: later },
    ] },
    { name: 'Companies', icon: Building, pages: [
      { name: 'Companies', path: '/back-office/companies', waits: later },
      { name: 'Salary and bulk files', path: '/back-office/salary-and-bulk-files', waits: later },
    ] },
    { name: 'To check', icon: Inbox, pages: [
      { name: 'To check', path: '/back-office/to-check' },
    ] },
    { name: 'Reports', icon: FileChartColumn, pages: [
      { name: 'Reports', path: '/back-office/reports', sees: ['reports.report.view'] },
      { name: 'One report', path: '/back-office/one-report', sees: ['reports.report.view'] },
    ] },
  ] },
  { id: 'accounting', name: 'Accounting', color: '#3538A5', sections: [
    { name: 'Home', icon: House, pages: [
      { name: 'Home', path: '/accounting', sees: ['reports.report.view'] },
    ] },
    { name: 'Journal', icon: BookOpen, pages: [
      { name: 'Entries', path: '/accounting/entries', sees: ['ledger.entry.view'] },
      { name: 'New entry', path: '/accounting/new-entry', sees: ['ledger.entry.view'] },
      { name: 'Frequent postings', path: '/accounting/frequent-postings', sees: ['ledger.rule.view'] },
    ] },
    { name: 'Ledger', icon: ListTree, pages: [
      { name: 'Chart of accounts', path: '/accounting/chart-of-accounts', sees: ['ledger.account.view'] },
      { name: 'Accounting rules', path: '/accounting/accounting-rules', sees: ['ledger.rule.view'] },
      { name: 'Activity mappings', path: '/accounting/activity-mappings', sees: ['ledger.mapping.view'] },
      { name: 'Opening balances', path: '/accounting/opening-balances', sees: ['ledger.entry.view'] },
      { name: 'Borrowing and assets', path: '/accounting/borrowing-and-assets', waits: later },
    ] },
    { name: 'Settlement', icon: GitCompare, pages: [
      { name: 'Prefunded accounts', path: '/accounting/prefunded-accounts', waits: later },
      { name: 'Partner matching', path: '/accounting/partner-matching', waits: later },
      { name: 'Billers', path: '/accounting/billers', waits: later },
      { name: 'Companies', path: '/accounting/companies', waits: later },
      { name: 'Suspense', path: '/accounting/suspense', waits: later },
    ] },
    { name: 'Currency', icon: Banknote, pages: [
      { name: 'Exchange rates', path: '/accounting/exchange-rates', waits: later },
      { name: 'Currency positions', path: '/accounting/currency-positions', waits: later },
      { name: 'Revaluation', path: '/accounting/revaluation', waits: later },
    ] },
    { name: 'Period end', icon: CalendarCheck, pages: [
      { name: 'Accruals', path: '/accounting/accruals', waits: later },
      { name: 'Provisioning', path: '/accounting/provisioning', waits: later },
      { name: 'Expected credit loss', path: '/accounting/expected-credit-loss', waits: later },
      { name: 'Closures', path: '/accounting/closures', waits: later },
    ] },
    { name: 'Reports', icon: FileChartColumn, pages: [
      { name: 'All reports', path: '/accounting/all-reports', sees: ['reports.report.view'] },
      { name: 'Trial balance', path: '/accounting/trial-balance', sees: ['reports.report.view'] },
      { name: 'Balance sheet', path: '/accounting/balance-sheet', sees: ['reports.report.view'] },
      { name: 'Income statement', path: '/accounting/income-statement', sees: ['reports.report.view'] },
    ] },
    { name: 'To check', icon: Inbox, pages: [
      { name: 'To check', path: '/accounting/to-check' },
    ] },
  ] },
  { id: 'administration', name: 'Administration', color: '#27507F', sections: [
    { name: 'Home', icon: House, pages: [
      { name: 'Home', path: '/administration', sees: ['access.user.view', 'organisation.office.view', 'jobs.job.view', 'secrets.secret.view', 'setup.step.view'] },
    ] },
    { name: 'Products', icon: Package, pages: [
      { name: 'Loans', path: '/administration/loans', sees: ['products.product.view'] },
      { name: 'Savings', path: '/administration/savings', sees: ['products.product.view'] },
      { name: 'Deposits', path: '/administration/deposits', sees: ['products.product.view'] },
      { name: 'Shares', path: '/administration/shares', sees: ['products.product.view'] },
      { name: 'Charges', path: '/administration/charges', sees: ['products.price.view'] },
      { name: 'Loan types', path: '/administration/loan-types', waits: later },
      { name: 'Account types', path: '/administration/account-types', waits: later },
      { name: 'Calculation', path: '/administration/calculation', waits: later },
      { name: 'All', path: '/administration/all-products', sees: ['products.product.view', 'products.price.view', 'products.risk.view'] },
    ] },
    { name: 'Organization', icon: Building2, pages: [
      { name: 'Offices', path: '/administration/offices', sees: ['organisation.office.view'] },
      { name: 'Office limits', path: '/administration/office-limits', waits: later },
      { name: 'Client blocks', path: '/administration/client-blocks', waits: later },
      { name: 'Employees', path: '/administration/employees', sees: ['organisation.employee.view'] },
      { name: 'Countries', path: '/administration/countries', sees: ['organisation.country.view'] },
      { name: 'Currencies', path: '/administration/currencies', sees: ['organisation.currency.view'] },
      { name: 'Exchange rules', path: '/administration/exchange-rules', waits: later },
      { name: 'All', path: '/administration/all-organization', sees: ['organisation.fund.view', 'organisation.payment_type.view', 'organisation.holiday.view', 'access.setting.view', 'imports.file.view'] },
    ] },
    { name: 'Partners', icon: Plug, pages: [
      { name: 'Integrations', path: '/administration/integrations', waits: later },
      { name: 'Menu builder', path: '/administration/menu-builder', waits: later },
      { name: 'Message texts', path: '/administration/message-texts', sees: ['messages.rule.view'] },
      { name: 'Account numbers', path: '/administration/account-numbers', sees: ['numbers.format.view'] },
      { name: 'Alias', path: '/administration/alias', waits: later },
      { name: 'Corporate services', path: '/administration/corporate-services', waits: later },
    ] },
    { name: 'Users', icon: UserCog, pages: [
      { name: 'Users', path: '/administration/users', sees: ['access.user.view'] },
      { name: 'Roles', path: '/administration/roles', sees: ['access.matrix.view'] },
      { name: 'Maker and checker', path: '/administration/maker-and-checker', sees: ['approvals.rule.view', 'approvals.times.view', 'approvals.stand_in.view', 'approvals.report.view'] },
      { name: 'Access review', path: '/administration/access-review', sees: ['access.review.view'] },
    ] },
    { name: 'Security', icon: Shield, pages: [
      { name: 'Security settings', path: '/administration/security-settings', sees: ['access.setting.view'] },
      { name: 'Secrets vault', path: '/administration/secrets-vault', sees: ['secrets.secret.view'] },
      { name: 'Staff sessions', path: '/administration/staff-sessions', sees: ['access.session.view', 'access.emergency.view'] },
      { name: 'Client phones', path: '/administration/client-phones', waits: later },
      { name: 'Audit trail', path: '/administration/audit-trail', sees: ['audit.line.view'] },
    ] },
    { name: 'System', icon: Settings, pages: [
      { name: 'Reports', path: '/administration/reports', sees: ['reports.definition.view', 'reports.run.view'] },
      { name: 'Jobs', path: '/administration/jobs', sees: ['jobs.job.view'] },
      { name: 'Data tables', path: '/administration/data-tables', sees: ['products.form.view'] },
      { name: 'Setup wizard', path: '/administration/setup-wizard', sees: ['setup.step.view'] },
      { name: 'Theme', path: '/administration/theme', sees: ['organisation.theme.save'] },
      { name: 'All', path: '/administration/all-system', sees: ['organisation.setting.view', 'messages.connection.view', 'messages.hook.view', 'products.form.view', 'access.system.view'] },
    ] },
    { name: 'To check', icon: Inbox, pages: [
      { name: 'To check', path: '/administration/to-check' },
    ] },
  ] },
  { id: 'compliance', name: 'Compliance', color: '#2B5C9E', sections: [
    { name: 'Cases', icon: Inbox, pages: [
      { name: 'Cases', path: '/compliance/cases', waits: later },
    ] },
    { name: 'Watch list', icon: ShieldAlert, pages: [
      { name: 'Watch list', path: '/compliance/watch-list', waits: later },
    ] },
    { name: 'Limits', icon: Gauge, pages: [
      { name: 'Limits and ratios', path: '/compliance/limits-and-ratios', waits: later },
    ] },
    { name: 'Reports', icon: FileChartColumn, pages: [
      { name: 'Reports', path: '/compliance/reports', waits: later },
    ] },
    { name: 'Rules', icon: Settings, pages: [
      { name: 'Rules', path: '/compliance/rules', waits: later },
    ] },
  ] },
];

/** In live only finished pages are shown; the other copies show what is still to come. With rights, a page is shown to those who may see something on it. */
export function shownMenus(live: boolean, rights?: Record<string, unknown>): Workspace[] {
  return menus.flatMap((w) => {
    const sections = w.sections.flatMap((s) => {
      const pages = s.pages.filter((p) => !(live && p.waits) && (!rights || !p.sees || p.sees.some((action) => action in rights)));
      return pages.length ? [{ ...s, pages }] : [];
    });
    // Everybody has own requests, and one place to see them is enough.
    const work = sections.some((s) => s.pages.some((p) => !p.path.endsWith('/to-check')));
    return work || (sections.length && w.id === 'back-office') ? [{ ...w, sections }] : [];
  });
}
