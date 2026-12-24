import assert from 'node:assert/strict';
import { test } from 'node:test';
import { begin, fits, placeOfKind, stepOf, toSend, type Description, type Field } from './kinds';

const fields: Field[] = [
  { name: 'type', label: 'Type', type: 'choice', start: 'flat', choices: [{ value: 'flat', name: 'Flat' }, { value: 'part', name: 'Percent' }] },
  { name: 'percent', label: 'Percent', type: 'percent', when: 'type=part' },
  { name: 'tax', label: 'Tax', type: 'yes_no' },
  { name: 'group', label: 'Group', type: 'item', when: 'tax=true' },
  { name: 'order', label: 'Order', type: 'rows', fields: [{ name: 'part', label: 'Part', type: 'choice', choices: [{ value: 'a', name: 'A' }, { value: 'b', name: 'B' }] }] },
];

test('a form begins with its first values', () => {
  assert.deepEqual(begin(fields), { type: 'flat', tax: false, order: [{ part: 'a' }, { part: 'b' }] });
});

test('fields that cannot be seen are not sent', () => {
  assert.equal(fits('type=flat,part', { type: 'part' }), true);
  assert.equal(fits('tax=true', { tax: false }), false);
  assert.deepEqual(toSend(fields, { type: 'flat', percent: '5', tax: true, group: 'x', order: [] }), { type: 'flat', tax: true, group: 'x' });
});

test('a problem opens the step of its field', () => {
  const d = { sections: [{ name: 'One', fields: [fields[0]] }, { name: 'Two', fields: fields.slice(1) }] } as Description;
  assert.equal(stepOf(d, 'content.order.2.part'), 1);
  assert.equal(stepOf(d, 'short_name'), -1);
  assert.equal(placeOfKind('survey'), '/administration/all-system/lists/survey');
  assert.equal(placeOfKind('loan'), '/administration/all-products/loan');
});
