import assert from 'node:assert/strict';
import { test } from 'node:test';
import { placeOf, waitingFor } from './requests';

test('how long something waits', () => {
  const now = Date.parse('2026-12-24T12:00:00Z');
  assert.equal(waitingFor('2026-12-24T11:59:00Z', now), '1 minute');
  assert.equal(waitingFor('2026-12-24T09:30:00Z', now), '2 hours');
  assert.equal(waitingFor('2026-12-20T12:00:00Z', now), '4 days');
  assert.equal(waitingFor('2026-12-24T12:00:05Z', now), '0 minutes');
});

test('a request is corrected where it was made', () => {
  assert.equal(placeOf('organisation.office.save', 'x'), '/administration/offices/x');
  assert.equal(placeOf('organisation.office.save', 'x', true), '/administration/offices');
  assert.equal(placeOf('products.risk.save', 'x', false, 'provisioning'), '/administration/all-products/provisioning/x');
  assert.equal(placeOf('products.form.save', 'x', true, 'survey'), '/administration/all-system/lists/survey/new');
  assert.equal(placeOf('organisation.fund.save', 'x'), '/administration/all-organization/funds');
  assert.equal(placeOf('ledger.entry.book', 'x'), '/accounting/new-entry');
  assert.equal(placeOf('ledger.account.save', 'x'), '/accounting/chart-of-accounts/x');
  assert.equal(placeOf('imports.money.book', 'x'), '/administration/all-organization/bulk-import/files/x');
  assert.equal(placeOf('approvals.rule.save', 'x'), '/administration/maker-and-checker');
  assert.equal(placeOf('clients.client.register', 'x', true), '/back-office/clients/new');
  assert.equal(placeOf('clients.client.save', 'x', false, undefined, '/v1/clients/x'), '/back-office/clients/x/edit');
  assert.equal(placeOf('clients.client.save', 'x', false, undefined, '/v1/clients/x/extra-fields/t/r'), '/back-office/clients/x');
  assert.equal(placeOf('clients.paper.save', 'x'), '/back-office/clients/x');
  assert.equal(placeOf('groups.group.save', 'x', true, 'center'), '/back-office/centers/new');
  assert.equal(placeOf('watch.hit.decide', 'x'), '/compliance/watch-list/x');
  assert.equal(placeOf('watch.names.use', 'x', true), '/compliance/watch-list/files/x');
  assert.equal(placeOf('watch.list.save', 'x', true), '/compliance/watch-list?tab=lists');
  assert.equal(placeOf('watch.list.save', 'x'), '/compliance/watch-list/lists/x');
  assert.equal(placeOf('clients.rule.save', 'x'), '/compliance/rules');
  assert.equal(placeOf('loans.application.save', 'x', true), '/back-office/loan-applications/new');
  assert.equal(placeOf('loans.application.save', 'x'), '/back-office/loan-applications/x/edit');
  assert.equal(placeOf('loans.decision.approve', 'x', false, undefined, '/v1/loan-applications/x/approve'), '/back-office/loan-applications/x');
  assert.equal(placeOf('loans.answer.record', 'x', false, undefined, '/v1/loan-applications/x/facts/y'), '/back-office/loan-applications/x/facts/y');
  assert.equal(placeOf('loans.connection.save', 'x'), '/back-office/loan-applications');
  assert.equal(placeOf('accounts.account.open', 'x', true, undefined, '/v1/accounts/x/opening'), '/back-office/savings/new');
  assert.equal(placeOf('accounts.transfer.make', 'other', false, undefined, '/v1/accounts/x/transfers'), '/back-office/savings/x');
  assert.equal(placeOf('accounts.movement.undo', 'x', false, undefined, '/v1/account-entries/y/undoing'), '/back-office/savings/x');
  assert.equal(placeOf('shares.trade.make', 'x', true, undefined, '/v1/share-accounts/x/opening'), '/back-office/shares/new');
  assert.equal(placeOf('shares.trade.make', 'x', false, undefined, '/v1/share-accounts/x/sales'), '/back-office/shares/x');
  assert.equal(placeOf('shares.dividend.declare', 'x', true, undefined, '/v1/dividends/x'), '/back-office/shares');
});
