/** The names of records as people say them. A record without a name here shows its own. */
export const records: Record<string, string> = {
  'access.user_account': 'User', 'access.system': 'Other system', 'access.role': 'Role', 'access.conflict': 'Rights that do not fit', 'access.review': 'Access review', 'access.emergency': 'Emergency access', 'access.security_setting': 'Security settings',
  'audit.line': 'Audit trail', 'organisation.office': 'Office', 'organisation.employee': 'Employee', 'organisation.level': 'Level', 'organisation.country': 'Country', 'organisation.country_tax': 'Tax and pension',
  'organisation.currency': 'Currency', 'organisation.fund': 'Fund', 'organisation.payment_type': 'Payment type', 'organisation.holiday': 'Holiday', 'organisation.institution': 'Institution', 'organisation.setting': 'Setting',
  'organisation.theme': 'Theme', 'approvals.request': 'Request', 'approvals.rule': 'Who checks', 'approvals.setting': 'Waiting time of requests', 'approvals.stand_in': 'Stand in',
  'ledger.account': 'Ledger account', 'ledger.mapping': 'Activity', 'ledger.rule': 'Accounting rule', 'ledger.entry': 'Journal entry', 'ledger.closing': 'Closed books', 'ledger.year': 'End of a year', 'ledger.suspense': 'Money not matched yet',
  'products.product': 'Product', 'products.price': 'Charge, tax or rate', 'products.risk': 'Rule for loans', 'products.form': 'List or data table', 'products.extra': 'Extra fields',
  'jobs.job': 'Job', 'jobs.run': 'Run of a job', 'jobs.part': 'Part of a job', 'organisation.business_date': 'Business date',
  'reports.definition': 'Report', 'reports.run': 'Report that was made',
  'imports.file': 'File with old data',
  'secrets.secret': 'Password or key', 'secrets.key': 'Encryption key', 'platform.data_key': 'Data key',
  'setup.step': 'Step of the setup', 'menus.menu': 'Menu', 'menus.form': 'Form for a service',
  'cash.drawer': 'Drawer', 'cash.cashier': 'Cashier', 'cash.turn': 'Open drawer', 'cash.move': 'Cash', 'cash.vault': 'Vault', 'cash.count': 'Cash count',
  'counter.payment': 'Payment at the counter', 'counter.rule': 'Amounts of the counter', 'counter.cheque': 'Cheque', 'remittances.remittance': 'Money sent by name', 'remittances.rule': 'Amounts and fee for money sent by name', 'counter.reading': 'List of small withdrawals',
  'numbers.format': 'Account number', 'numbers.office_code': 'Office code in account numbers',
  'clients.client': 'Client', 'clients.paper': 'Paper of a client', 'clients.note': 'Note', 'clients.rule': 'Rules for clients', 'groups.meeting': 'Meeting',
  'collateral.item': 'Security of a client', 'surveys.survey': 'Survey of a client',
  'loans.application': 'Loan application', 'recovery.loan': 'Late loan', 'collections.sheet': 'Collection sheet', 'recovery.rule': 'Steps for late loans', 'complaints.complaint': 'Complaint', 'devices.registration': 'Phone of a client', 'devices.phone': 'Phone', 'devices.access': 'Access to the client app', 'devices.alert': 'Alert about a phone', 'devices.rule': 'Rules for client phones', 'deaths.case': 'Death of a client', 'complaints.rule': 'Days to answer a complaint', 'committee.meeting': 'Meeting of the credit committee', 'loans.rule': 'Rules for loans', 'loans.connection': 'Connected clients', 'loans.account': 'Loan',
  'matching.source': 'Account at a bank or company', 'matching.line': 'Line of a statement', 'matching.match': 'Matched lines',
  'accounts.account': 'Account', 'accounts.handover': 'Unclaimed money for the authority', 'accounts.unclaimed_rule': 'Rule for unclaimed money', 'shares.account': 'Share account', 'shares.dividend': 'Dividend',
  'limits.limit': 'Limit of an office', 'limits.national': 'Limits of the National Bank', 'limits.special': 'Special limit', 'limits.exception': 'Exception', 'limits.block': 'Client block', 'limits.rule': 'Rules for blocks',
  'monitoring.alert': 'Alert', 'monitoring.case': 'Case', 'monitoring.rule': 'Rule that looks at payments', 'monitoring.payment': 'Payment that waited', 'monitoring.large': 'Large cash',
  'authority.ratio': 'Ratio', 'authority.form': 'What the authority wants', 'authority.report': 'Report for the authority',
  'watch.list': 'Watch list', 'watch.load': 'File with names', 'watch.rule': 'When names are alike', 'watch.hit': 'Name like one on a list', 'watch.found': 'Names like those on a list',
  'provisions.month': 'Provisions of a month', 'provisions.rule': 'Rule for provisions', 'possible.debt': 'Possible debt',
};
/** Groups and centers are kept like clients, so only the action tells them apart. */
export const recordName = (record: string, action = '') => (record === 'clients.client' && action.startsWith('groups.') ? 'Group or center' : records[record] ?? record.split('.').at(-1)!.replaceAll('_', ' '));
