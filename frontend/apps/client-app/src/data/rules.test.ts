import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addMonthsToDay, dayFromNumber, dayNumber, money, parseMoney, typedMoney, weekday } from '@binas/format';
import { budgetState, isEasyPin, loanCost, statement } from './rules';
import { ACCOUNTS, CATEGORIES, LINES, SCHEDULE } from './sample';

test('money is read and shown without floats', () => {
  assert.equal(parseMoney('1,234.5'), 123450);
  assert.equal(parseMoney('0.29'), 29);
  assert.equal(parseMoney(''), 0);
  assert.equal(money(-550080), '-5,500.80');
  assert.equal(typedMoney('0012345.678'), '12,345.67');
});
test('days', () => {
  assert.equal(weekday('2026-12-23'), 2);
  assert.equal(dayFromNumber(dayNumber('2026-12-31') + 1), '2027-01-01');
  assert.equal(addMonthsToDay('2026-01-31', 1), '2026-02-28');
});
test('the lines of every account end at its balance and never go below zero', () => {
  for (const a of ACCOUNTS) {
    const s = statement(LINES, a.id, a.balance, '2023-02-04', '2026-12-23');
    assert.equal(s.close, a.balance);
    assert.ok(s.open >= 0, a.id);
    s.rows.forEach((r) => assert.ok(r.after >= 0, `${a.id} ${r.day}`));
  }
});
test('mini statement of December, as in the design', () => {
  const s = statement(LINES, 'day', 932000, '2026-12-01', '2026-12-23');
  assert.deepEqual([s.open, s.in, s.out, s.close, s.rows.length], [1640500, 450000, 1158500, 932000, 18]);
});
test('budgets of December, as in the design', () => {
  const spent = (c: string) => LINES.filter((l) => l.category === c && l.day >= '2026-12-01').reduce((t, l) => t - l.amount, 0);
  assert.deepEqual(CATEGORIES.map((c) => spent(c.id)), [235000, 116500, 100000, 290000, 120000, 32000, 250000, 15000, 0]);
  assert.equal(budgetState(150000, 135000, 80).level, 'near');
  assert.equal(budgetState(250000, 250000, 80).level, 'full');
  assert.equal(budgetState(400000, 438000, 80).level, 'over');
});
test('a loan is paid back to zero', () => {
  const c = loanCost(4000000, 12, 18, '2026-12-23');
  assert.equal(c.each, 366720);
  assert.equal(c.rows.at(-1)!.left, 0);
  assert.equal(c.rows.reduce((t, r) => t + r.amount, 0), 4000000 + c.interest);
  assert.equal(SCHEDULE.at(-1)!.left, 0);
});
test('easy PINs', () => {
  assert.ok(isEasyPin('123456') && isEasyPin('111111') && isEasyPin('654321'));
  assert.ok(!isEasyPin('274913'));
});
