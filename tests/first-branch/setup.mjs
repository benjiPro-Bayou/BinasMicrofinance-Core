// The first day of the institution: offices, staff, rules, products and the
// clients of the old system.

import { Person, newID, until } from './people.mjs';
import { between, birr, person, phone, plus } from './sample.mjs';

export const staff = [
  // user name, role, office, a member of staff
  ['samuel.lema', 'Branch manager', 'Bole'],
  ['ruth.kebede', 'Supervisor', 'Bole'],
  ['martha.assefa', 'Teller', 'Bole'],
  ['biniam.haile', 'Teller', 'Bole'],
  ['selam.girma', 'Loan officer', 'Bole'],
  ['daniel.mekonnen', 'Loan officer', 'Bole'],
  ['liya.solomon', 'Branch manager', 'Merkato'],
  ['mikael.tadesse', 'Supervisor', 'Merkato'],
  ['sara.worku', 'Teller', 'Merkato'],
  ['elias.negash', 'Loan officer', 'Merkato'],
  ['tewodros.alemu', 'District manager', 'Addis Ababa district'],
  ['helen.desalegn', 'Accountant', 'Head office'],
  ['yared.bekele', 'Finance manager', 'Head office'],
  ['rahel.tefera', 'Compliance officer', 'Head office'],
  ['kaleb.fikre', 'Compliance officer', 'Head office'],
  ['nardos.gebre', 'Credit committee', 'Head office'],
  ['robel.ayele', 'Credit committee', 'Head office'],
  ['marta.demissie', 'Chief executive', 'Head office'],
  ['fitsum.abera', 'Back office', 'Head office'],
  ['winta.hagos', 'Auditor', 'Head office'],
];

export async function setUp(password, codes, list, say) {
  const abel = await new Person('abel.desta', password).begins(codes.abel);
  const hana = await new Person('hana.tesfaye', password).begins(codes.hana);
  abel.checkedBy(hana);
  const s = { abel, hana, password, first: (await abel.read('/jobs')).business_date, offices: {}, users: {}, employees: {}, products: {}, clients: [], savings: [], loans: [], groups: [], drawers: {}, forTheApp: [] };
  const named = async (path, name) => {
    const found = (await abel.all(path)).find((x) => x.name === name);
    if (!found) throw new Error(`${path} has no ${name}`);
    return found.id;
  };
  const accounts = Object.fromEntries((await abel.all('/ledger/accounts')).map((a) => [a.code, a.id]));
  s.accounts = accounts;

  say('offices, taxes and holidays');
  s.offices['Head office'] = await named('/offices?search=head', 'Head office');
  const levels = Object.fromEntries((await abel.all('/levels')).map((l) => [l.name, l.id]));
  for (const [name, code, level, parent] of [['Addis Ababa district', 'D-AA', 'District', 'Head office'], ['Bole', 'BOL', 'Branch', 'Addis Ababa district'], ['Merkato', 'MER', 'Branch', 'Addis Ababa district'], ['Oromia district', 'D-OR', 'District', 'Head office'], ['Adama', 'ADA', 'Branch', 'Oromia district']]) {
    s.offices[name] = newID();
    await abel.put(`/offices/${s.offices[name]}`, { version: 0, name, external_id: code, level_id: levels[level], parent_id: s.offices[parent], country_code: 'ET', opened_on: '2020-01-01', details: {} });
  }
  await abel.put('/countries/ET/taxes/2026-01-01', { version: 0, rules: { interest_tax: '5', pension_staff: '7', pension_company: '11', income_bands: [{ above: '0', rate: '0' }] } });
  await abel.put(`/holidays/${newID()}`, { version: 0, name: 'Christmas', description: '', first_day: '2027-01-07', last_day: '2027-01-07', moves_to: 'next_working_day', office_id: s.offices['Head office'], status: 'active' });
  await abel.put(`/funds/${newID()}`, { version: 0, name: 'Own money', status: 'active' });

  say(`${staff.length} members of staff with their roles`);
  const roles = Object.fromEntries((await abel.read('/role-matrix')).roles.map((r) => [r.name, r.id]));
  for (const [username, role, office] of staff) {
    const [first_name, last_name] = username.split('.').map((w) => w[0].toUpperCase() + w.slice(1));
    const employee_id = newID();
    await abel.put(`/employees/${employee_id}`, { version: 0, first_name, last_name, office_id: s.offices[office], loan_officer: role === 'Loan officer', joined_on: '2020-01-01', status: 'active', external_id: `E-${first_name.toUpperCase()}` });
    const id = newID();
    const made = await abel.put(`/users/${id}`, { version: 0, username, first_name, last_name, phone: phone(), office_id: s.offices[office], employee_id, needs_app: false, starts_on: '2020-01-01', status: 'active' });
    await abel.put(`/users/${id}/roles`, { version: 1, roles: [{ role_id: roles[role], starts_on: '2020-01-01', office_id: ['Branch manager', 'District manager', 'Supervisor', 'Teller', 'Loan officer'].includes(role) ? s.offices[office] : undefined }] });
    s.users[username] = await new Person(username, password).begins(made.test_code);
    s.employees[username] = employee_id;
  }
  const u = s.users;
  for (const maker of ['selam.girma', 'daniel.mekonnen', 'ruth.kebede', 'martha.assefa', 'biniam.haile']) u[maker].checkedBy(u['ruth.kebede'], u['samuel.lema']);
  for (const maker of ['elias.negash', 'mikael.tadesse', 'sara.worku']) u[maker].checkedBy(u['mikael.tadesse'], u['liya.solomon']);
  for (const maker of ['samuel.lema', 'liya.solomon']) u[maker].checkedBy(u['tewodros.alemu']);
  u['helen.desalegn'].checkedBy(u['yared.bekele']);
  u['rahel.tefera'].checkedBy(u['kaleb.fikre']);
  u['kaleb.fikre'].checkedBy(u['rahel.tefera']);

  say('watch list');
  const load = await u['rahel.tefera'].upload(`/watch-lists/${await named('/watch-lists', 'United Nations Security Council list')}/files`, 'list.csv', list);
  await u['rahel.tefera'].does(`/watch-loads/${load.id}/use`);

  say('products');
  const add = async (path, name, short, content, sample) => {
    const id = newID();
    const tried = await abel.send('POST', `${path}/try`, { content, sample });
    if (tried.status !== 200) throw new Error(`${name}: ${JSON.stringify(tried.said)}`);
    await abel.put(`${path}/${id}`, { name, short_name: short, status: 'active', content, version: 0, tested: { sample, result: tried.said } });
    return id;
  };
  const type = (name) => named('/products/account_type', name);
  const books = { control: accounts['21100'], reference: accounts['10200'], interest_expense: accounts['51100'], interest_payable: accounts['21500'], fee_income: accounts['41200'] };
  const saving = { currency: 'ETB', compounding: 'monthly', posted: 'monthly', calculated_on: 'daily', days_year: '365', method_accounting: 'accrual', ...books };
  const sample = { date: s.first, amount: '40000' };
  const year = { balance: '10000', date: s.first, months: 1 };
  s.products.savings = await add('/products/savings', 'Voluntary savings', 'VOL', { ...saving, account_type: await type('Voluntary savings'), rate: '7' }, year);
  s.products.women = await add('/products/savings', 'Women savings', 'WOM', { ...saving, account_type: await type('Women savings'), rate: '8' }, year);
  s.products.fixed = await add('/products/fixed_deposit', 'Fixed deposit', 'FIX', { ...saving, posted: 'end', calculated_on: undefined, account_type: await type('Fixed deposit'), deposit_usual: '20000', deposit_least: '5000', term_unit: 'months', term_least: 3, term_multiple: 1, term_most: 24, early_penalty: true, early_penalty_rate: '2', early_penalty_on: 'whole', chart: [{ term_from: 1, term_to: 11, amount_from: '0', rate: '9' }, { term_from: 12, amount_from: '0', rate: '11' }] }, { term: 12, date: s.first });
  const fee = await add('/prices/charge', 'Processing fee', undefined, { applies_to: 'loan', currency: 'ETB', loan_when: 'disbursal', type: 'amount', percent: '1', paid_by: 'regular' }, { amount: '10000' });
  const loan = {
    currency: 'ETB', every: 1, rate_kind: 'fixed', rate_least: '12', rate_usual: '18', rate_most: '24', rate_per: 'year', amortization: 'installments', method: 'declining', calculated: 'period', days_year: '365', days_month: '30',
    schedule: 'cumulative', order: 'penalty_fee_interest_principal', extra_money: 'next', bucket: await named('/risk-rules/delinquency_bucket', 'Standard 4 ranges'), method_accounting: 'accrual', changeable: true, loan_type: 'business', charges: [fee],
    fund_source: accounts['10200'], portfolio: accounts['12100'], interest_receivable: accounts['13100'], fees_receivable: accounts['13200'], penalties_receivable: accounts['13300'], suspense: accounts['10900'], interest_income: accounts['41100'],
    fee_income: accounts['41200'], penalty_income: accounts['41400'], recovery_income: accounts['41500'], losses: accounts['53200'], goodwill: accounts['53300'], overpayment: accounts['21800'],
  };
  s.products.business = await add('/products/loan', 'Business loan', 'BUS', { ...loan, amount_least: '5000', amount_usual: '40000', amount_most: '900000', count_least: 3, count_usual: 12, count_most: 36, unit: 'months', committee_above: '200000' }, sample);
  s.products.group = await add('/products/loan', 'Group loan', 'GRP', { ...loan, savings_percent: '10', amount_least: '2000', amount_usual: '15000', amount_most: '60000', count_least: 8, count_usual: 24, count_most: 52, unit: 'weeks' }, { date: s.first, amount: '15000' });

  await oldBooks(s, abel, say);

  say('drawers and the cash of the vaults');
  // Up to 5,000 a day a client takes out without a second person.
  const rule = (await abel.read('/counter/rules')).items.find((r) => !r.office) ?? { id: newID(), version: 0 };
  await abel.put(`/counter/rules/${rule.id}`, { version: rule.version, alone: '5000', elsewhere: '25000', reason: 'As the board decided' });
  for (const [office, boss, cash, windows] of [['Bole', 'ruth.kebede', 900000, { 'Window 1': 'martha.assefa', 'Window 2': 'biniam.haile' }], ['Merkato', 'mikael.tadesse', 500000, { 'Window 1': 'sara.worku' }]]) {
    const at = s.offices[office];
    for (const [name, teller] of Object.entries(windows)) {
      const drawer = newID();
      await u[boss].put(`/drawers/${drawer}`, { version: 0, office_id: at, name, most: [{ currency: 'ETB', most: '400000.00' }], status: 'active' });
      await u[boss].put(`/drawers/${drawer}/cashiers/${newID()}`, { version: 0, user_id: u[teller].id, starts_on: s.first, ends_on: plus(s.first, 300) });
      s.drawers[teller] = { id: drawer, office, boss };
    }
    await u[boss].does(`/offices/${at}/vault/bank`, { direction: 'from_bank', account_id: accounts['10200'], currency: 'ETB', notes: { 200: cash / 400, 100: cash / 400, 50: cash / 1000, 10: cash / 100, 1: 0.1 * cash }, slip: 'First cash' });
  }

  // Nobody knows the real price yet. This one is invented, as everything here.
  const bulk = await abel.read('/bulk-rule');
  await abel.put('/bulk-rule', { ...bulk, sms_price: '0.35' });

  // The setup wizard: whatever is there only needs somebody who says that it
  // is right. The script stops when a step is still missing something.
  say('the setup wizard');
  for (const step of (await abel.read('/setup')).steps) if (step.state === 'to_confirm') await abel.put(`/setup/${step.step}`, { version: step.version, confirmed: true });
  const open = (await abel.read('/setup')).steps.filter((x) => !['done', 'later'].includes(x.state));
  if (open.length) throw new Error(`the setup is not finished: ${JSON.stringify(open)}`);
  return s;
}

// oldBooks brings the clients, savings, deposits and loans of the old system.
// The books get the same sums on the same day, and at the end both must agree.
async function oldBooks(s, abel, say) {
  const { first, accounts } = s;
  const helen = s.users['helen.desalegn'];
  const rows = { persons: [], savings: [], deposits: [], loans: [] };
  const sums = {};
  const adds = (office, code, amount) => {
    sums[office] ??= {};
    sums[office][code] = (sums[office][code] ?? 0) + Math.round(amount * 100);
  };
  for (let n = 1; n <= 60; n++) {
    const office = n <= 40 ? 'Bole' : 'Merkato';
    const officer = n <= 20 ? 'SELAM' : n <= 40 ? 'DANIEL' : 'ELIAS';
    const p = person();
    const mobile = phone();
    if (n <= 3) s.forTheApp.push({ first: p.first_name, last: p.last_name, mobile });
    rows.persons.push([`A-${n}`, office === 'Bole' ? 'BOL' : 'MER', p.first_name, p.middle_name, p.last_name, p.born_on, p.gender, 'ET', mobile, 'Addis Ababa', 'Trade', 'Kebele ID', `KB-${10000 + n}`, '2029-01-01', `E-${officer}`, plus(first, -between(300, 2500)), 'Full check']);
    const balance = between(500, 60000);
    rows.savings.push([`S-${n}`, `A-${n}`, 'Voluntary savings', 'ETB', birr(balance), plus(first, -between(200, 280)), plus(first, -between(2, 60))]);
    adds(office, '21100', balance);
    if (n % 8 === 0) {
      const amount = 5000 * between(2, 20);
      const interest = birr(amount * 0.0075);
      rows.deposits.push([`D-${n}`, `A-${n}`, 'Fixed deposit', 'ETB', birr(amount), interest, birr(amount), plus(first, -30), 12, 11, 'pay_out', `S-${n}`]);
      adds(office, '21100', amount);
      adds(office, '21500', interest);
    }
    if (n % 3 === 0) {
      const amount = 10000 * between(2, 12);
      const [paid, left] = [between(2, 8), between(3, 10)];
      const principal = Math.round(amount * left / (paid + left));
      const late = n % 12 === 0;
      const part = late ? Math.round(principal / left) : 0;
      const interest = birr(principal * 0.015 * 0.6);
      const lateInterest = late ? birr(principal * 0.015) : 0;
      rows.loans.push([`L-${n}`, `A-${n}`, 'Business loan', 'ETB', birr(amount), plus(first, -30 * paid - 12), birr(principal), interest, plus(first, between(3, 26)), left, 18, late ? plus(first, -between(8, 40)) : '', late ? birr(part) : '', lateInterest || '', `E-${officer}`, `S-${n}`, n % 2 ? 'yes' : '']);
      adds(office, '12100', principal);
      adds(office, '13100', Number(interest) + Number(lateInterest));
    }
  }
  say('the books of the old system');
  for (const [office, own] of Object.entries(sums)) {
    const debit = { '12100': own['12100'], '13100': own['13100'], '10200': 400000000 };
    const credit = { '21100': own['21100'], '21500': own['21500'] };
    credit['31100'] = Object.values(debit).reduce((a, b) => a + b) - Object.values(credit).reduce((a, b) => a + b);
    const side = (o) => Object.entries(o).map(([code, cents]) => ({ account_id: accounts[code], amount: birr(cents / 100) }));
    await helen.does('/ledger/opening-balances', { office_id: s.offices[office], currency: 'ETB', date: first, debit: side(debit), credit: side(credit) });
  }

  const loads = async (who, kind, head, list, money) => {
    say(`${list.length} rows: ${kind}`);
    const f = await who.upload(`/import-kinds/${kind}/files`, `${kind}.csv`, [head, ...list.map((r) => r.join(';'))].join('\n') + '\n');
    const state = (want) => until(`${kind} ${want}`, 180, async () => {
      const now = await who.read(`/imports/${f.id}`);
      return now.file.state === want && now;
    });
    const tried = await state('tried');
    if (tried.file.bad > 0 || tried.file.rows_bad > 0) throw new Error(JSON.stringify(tried).slice(0, 3000));
    await who.does(`/imports/${f.id}/${money ? 'booking' : 'load'}`, { old: tried.file.sums.map((x) => ({ name: x.name, value: x.file })) });
    const done = await state('done');
    if (Number(done.file.added) !== list.length) throw new Error(`${kind}: ${JSON.stringify(done).slice(0, 3000)}`);
  };
  await loads(abel, 'persons', 'Number;Office;First name;Middle name;Last name;Born on;Gender;Citizenship;Mobile;City;Source of the money;ID type;ID number;ID valid until;Officer;Since;Level', rows.persons);
  await loads(helen, 'savings_accounts', 'Number;Client;Product;Currency;Balance;Opened on;Last used on', rows.savings, true);
  await loads(helen, 'deposit_accounts', 'Number;Client;Product;Currency;Balance;Interest;Amount;Began on;Term;Rate;At the end;Money goes to', rows.deposits, true);
  await loads(helen, 'loan_accounts', 'Number;Client;Product;Currency;Loan;Paid out on;Principal;Interest;Next payment;Payments left;Rate;Was due on;Late principal;Late interest;Officer;Savings account;By itself', rows.loans, true);
}
