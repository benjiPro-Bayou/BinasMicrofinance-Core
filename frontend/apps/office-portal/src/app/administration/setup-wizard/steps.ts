import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

type Step = Schemas['SetupStep'];

/** Where each step is done, and the right to see that page. A step without a place waits for a later stage. */
export const places: Record<string, [path: string, sees: string]> = {
  offices: ['/administration/offices', 'organisation.office.view'],
  country: ['/administration/countries', 'organisation.country.view'],
  currencies: ['/administration/currencies', 'organisation.currency.view'],
  calendar: ['/administration/all-organization/calendar', 'organisation.holiday.view'],
  employees: ['/administration/employees', 'organisation.employee.view'],
  funds: ['/administration/all-organization/funds', 'organisation.fund.view'],
  chart: ['/accounting/chart-of-accounts', 'ledger.account.view'],
  activities: ['/accounting/activity-mappings', 'ledger.mapping.view'],
  roles: ['/administration/roles', 'access.matrix.view'],
  users: ['/administration/users', 'access.user.view'],
  sign_in: ['/administration/security-settings', 'access.setting.view'],
  charges: ['/administration/charges', 'products.price.view'],
  loans: ['/administration/loans', 'products.product.view'],
  savings: ['/administration/savings', 'products.product.view'],
  clients: ['/compliance/watch-list', 'watch.list.view'],
  maker_checker: ['/administration/maker-and-checker', 'approvals.rule.view'],
  jobs: ['/administration/jobs', 'jobs.job.view'],
  import: ['/administration/all-organization/bulk-import', 'imports.file.view'],
};

export const stateOf = (s: Step): [string, Tone] =>
  s.state === 'done' ? ['Completed', 'good'] : s.state === 'later' ? ['Comes later', 'off'] : s.state === 'missing' ? ['Pending', 'wait'] : s.waits ? ['Waits for approval', 'info'] : ['To confirm', 'wait'];
