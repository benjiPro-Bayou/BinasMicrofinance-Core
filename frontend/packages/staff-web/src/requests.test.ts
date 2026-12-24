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
});
