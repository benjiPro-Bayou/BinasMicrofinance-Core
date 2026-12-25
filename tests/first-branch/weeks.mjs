// The first weeks at the counter: every day is opened, worked and closed, and
// the program ends every night.
import { newID, until } from './people.mjs';
import { between, birr, chance, inNotes, isSunday, one, person, phone, picture, plus } from './sample.mjs';

// The last evening of the sample: this day is worked, but not ended.
export const lastDay = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Africa/Addis_Ababa' }).format(new Date());

export async function weeks(s, say) {
  const { users: u } = s;
  await findOld(s);
  s.payout = u['fitsum.abera'].checkedBy(u['samuel.lema'], u['liya.solomon'], s.abel);
  s.branches = {
    Bole: { id: s.offices.Bole, manager: 'samuel.lema', boss: 'ruth.kebede', tellers: ['martha.assefa', 'biniam.haile'], officers: ['selam.girma', 'daniel.mekonnen'], groups: [] },
    Merkato: { id: s.offices.Merkato, manager: 'liya.solomon', boss: 'mikael.tadesse', tellers: ['sara.worku'], officers: ['elias.negash'], groups: [] },
  };
  let day = s.first;
  for (let n = 0; ; n++) {
    s.day = day;
    if (!isSunday(day) || day === lastDay()) for (const b of Object.values(s.branches)) await work(s, b, n, day === lastDay());
    if (n === 0) await proof(s, say);
    if (day === lastDay()) break;
    if (n > 8 && day.endsWith('-05')) await monthEnd(s, day);
    await night(s);
    say(`${day} is worked and ended`);
    day = plus(day, 1);
  }
  await waiting(s);
  await proof(s, say);
  say('the last day is worked and stays open, and some work waits for a yes');
}

// monthEnd: the accountant books the provisions and closes the month before.
async function monthEnd(s, day) {
  const helen = s.users['helen.desalegn'];
  const until_ = plus(`${day.slice(0, 7)}-01`, -1);
  await s.abel.does('/jobs/provisions/run');
  const month = await until(`the provisions of ${until_}`, 60, async () => (await helen.all('/provisions/months?currency=ETB')).find((m) => m.ends_on === until_));
  await helen.does(`/provisions/months/${month.id}/book`, { version: month.version });
  await helen.does('/ledger/closings', { office_id: s.offices['Head office'], below: true, until: until_, comment: 'Month end' });
}

// night ends a day, as the program does by itself at half past midnight.
export async function night(s) {
  await s.abel.does('/jobs/day_end/run');
  const next = plus(s.day, 1);
  await until(`the day ${next}`, 180, async () => {
    const jobs = await s.abel.read('/jobs');
    const run = jobs.items.find((j) => j.job === 'day_end').last_run;
    if (run?.state === 'failed') throw new Error(`the night of ${s.day}: ${JSON.stringify(run)}`);
    return jobs.business_date === next && run.state !== 'running';
  });
}

// findOld reads what came from the old system.
async function findOld(s) {
  s.accounts_of = {};
  for (const office of ['Bole', 'Merkato']) {
    const at = s.offices[office];
    s.accounts_of[office] = (await s.abel.all(`/accounts?kind=savings&below=${at}&limit=100`)).reverse().map((a) => ({ id: a.id, client: a.client?.id }));
  }
}

async function work(s, b, n, last) {
  const { users: u } = s;
  const boss = u[b.boss];
  const tellers = b.tellers.map((t) => u[t]);
  for (const teller of tellers) {
    await teller.does('/my-drawer/open', { drawer_id: s.drawers[teller.username].id, cash: [{ currency: 'ETB', amount: '150000.00', note: 'For the day' }] });
    const move = (await teller.read('/my-drawer')).moves.find((m) => m.to_me);
    await teller.does(`/cash-moves/${move.id}/accept`, { notes: inNotes(150000) });
  }
  await deposits(s, b, tellers);
  if (n % 2 === 0 && n < 24) await newClient(s, b, one(tellers));
  await groups(s, b, n, tellers);
  await lends(s, b, n);
  await repays(s, b, tellers);
  await special(s, b, n, tellers);
  if (last) return;
  for (const teller of tellers) {
    const { turn } = await teller.read('/my-drawer');
    const cash = turn.cash.map((c) => ({ currency: c.currency, expected: c.amount, notes: inNotes(c.amount) }));
    await teller.does('/my-drawer/close', { turn_id: turn.id, counts: cash });
  }
  // The supervisor reads the small withdrawals that nobody checked.
  const { payments } = await boss.read(`/counter/unchecked?office=${b.id}&day=${s.day}`);
  if (payments) await boss.does('/counter/unchecked', { office_id: b.id, day: s.day, payments });
  const vault = await boss.read(`/offices/${b.id}/vault`);
  await boss.does(`/offices/${b.id}/vault/close-day`, { counts: vault.cash.map((c) => ({ currency: c.currency, expected: c.amount, notes: inNotes(c.amount) })) });
}

async function deposits(s, b, tellers) {
  const name = b.id === s.offices.Bole ? 'Bole' : 'Merkato';
  for (let i = between(4, 8); i > 0; i--) {
    const teller = one(tellers);
    const a = one(s.accounts_of[name]);
    if (chance() < 0.65) await teller.does('/counter/deposits', { account_id: a.id, amount: birr(50 * between(2, 120)) });
    else {
      const { account } = await teller.read(`/accounts/${a.id}`);
      const most = Math.min(9000, Number(account.available) - 100);
      if (most > 200) await teller.does('/counter/withdrawals', { account_id: a.id, amount: birr(50 * between(2, Math.floor(most / 50))), seen: true });
    }
  }
}

async function newClient(s, b, teller, who) {
  const officer = s.users[who ?? one(b.officers)];
  const p = person();
  const id = newID();
  const paper = async (kind, more = {}) => ({ id: newID(), paper: { version: 0, kind, files: [(await officer.upload('/files', `${kind}.png`, picture(kind))).id], status: 'active', ...more } });
  await officer.does(`/clients/${id}/registration`, {
    client: {
      version: 0, office_id: b.id, staff_id: s.employees[officer.username], mobile: phone(), person: { ...p, marital_status: 'Married', profession: 'Trader' }, language: 'am',
      work: { income_source: 'Trade', business: one(['Vegetable stand', 'Coffee house', 'Tailor shop', 'Small bakery', 'Taxi']), years: between(1, 12), monthly_income: birr(1000 * between(12, 45)), monthly_expenses: birr(1000 * between(4, 9)) },
      addresses: [{ type: 'home', country: 'ET', areas: ['Addis Ababa', '', String(between(1, 15)).padStart(2, '0'), String(between(1, 20)).padStart(2, '0')], city: 'Addis Ababa', current: true }],
    },
    papers: [await paper('photo'), await paper('signature'), await paper('identity', { type: 'Kebele ID', number: `KN-${70000 + s.clients.length}`, country: 'ET', issued_on: plus(s.day, -400), valid_until: plus(s.day, 1400) })],
  });
  const account = newID();
  await officer.put(`/accounts/${account}/opening`, { client_id: id, product_id: p.gender === 'Female' ? s.products.women : s.products.savings, people: [] });
  await teller.does('/counter/deposits', { account_id: account, amount: birr(100 * between(3, 40)) });
  const client = { id, account, officer: officer.username, name: `${p.first_name} ${p.last_name}`, office: b.id, since: s.day };
  s.clients.push(client);
  return client;
}

// groups founds a group in the first week. It meets every week, and the loan
// officer brings the money to a teller with a collection sheet.
async function groups(s, b, n, tellers) {
  const officer = s.users[b.officers[0]];
  if (n === 1) {
    const members = [];
    for (let i = 0; i < 5; i++) members.push(await newClient(s, b, tellers[0], b.officers[0]));
    const id = newID();
    const name = b.id === s.offices.Bole ? 'Selam savers' : 'Abay traders';
    await officer.put(`/groups/${id}`, { version: 0, kind: 'group', name, office_id: b.id, staff_id: s.employees[officer.username], members: members.map((m) => m.id), roles: [{ member_id: members[0].id, role: 'Leader' }, { member_id: members[1].id, role: 'Treasurer' }],
      schedule: { starts_on: plus(s.day, 1), time: '09:00', repeats: 'week', every: 1, place: 'Kebele hall' } });
    b.group = { id, name, members };
  }
  if (n === 2) b.group.loans = await loan(s, b, { client: b.group.id, officer: officer.username, product: s.products.group, members: b.group.members.map((m) => ({ ...m, amount: 1000 * between(8, 25) })), count: 24 });
  if (n > 8 && n % 7 === 2) {
    const start = await officer.read(`/collection-sheets/start?group=${b.group.id}`);
    const lines = [];
    const came = [];
    start.clients.forEach((c, i) => {
      // The last member stays away from the third meeting on.
      const absent = i === 4 && n > 16;
      came.push({ client_id: c.client.id, group_id: b.group.id, came: absent ? 'absent' : i === 2 ? 'late' : 'present' });
      if (absent) return;
      for (const l of c.loans) if (Number(l.due) > 0) lines.push({ client_id: c.client.id, loan_id: l.id, amount: birr(Math.ceil(Number(l.due) * 20) / 20) });
      if (c.savings[0]) lines.push({ client_id: c.client.id, account_id: c.savings[0].id, amount: birr(50 * between(1, 4)) });
    });
    const sheet = newID();
    await officer.put(`/collection-sheets/${sheet}`, { version: 0, group_id: b.group.id, day: s.day, currency: 'ETB', note: 'Kebele hall', came, lines });
    await tellers[0].does(`/collection-sheets/${sheet}/cash`, { version: 1, cash: birr(lines.reduce((sum, l) => sum + Number(l.amount), 0)) });
  }
}

// loan goes the whole way: asked for, looked at, approved, accepted, paid out.
async function loan(s, b, { client, officer, product, members, count, until: stop = 'paid', income = 30000 }) {
  const maker = s.users[officer];
  const id = newID();
  const at = `/loan-applications/${id}`;
  const form = { version: 0, client_id: client, product_id: product, officer_id: s.employees[officer], payout_on: s.day, count, members: members.map((m) => ({ client_id: m.id, amount: birr(m.amount), purpose: 'Buy stock', income: birr(income), expenses: birr(income * 0.25) })), guarantors: [], security: [], files: [] };
  await maker.put(at, form);
  const version = async () => (await maker.read(at)).version;
  await maker.does(`${at}/stage`, { version: await version(), stage: 'checks', owner_id: s.employees[officer] });
  if (stop === 'checks') return id;
  const yes = { version: await version(), amounts: members.map((m) => ({ client_id: m.id, amount: birr(m.amount) })), payout_on: s.day };
  if (stop === 'committee') {
    const { status, said } = await maker.asks('POST', `${at}/committee`, yes);
    if (status !== 202) throw new Error(`the committee: ${status} ${JSON.stringify(said)}`);
    for (const name of ['nardos.gebre', 'robel.ayele']) {
      const vote = await s.users[name].asks('POST', `/requests/${said.request_id}/answer`, { answer: 'approve' });
      if (vote.status !== 200) throw new Error(`the vote of ${name}: ${JSON.stringify(vote.said)}`);
    }
  } else await maker.does(`${at}/approve`, yes);
  for (const m of members) {
    const signed = await maker.upload('/files', 'signed.png', picture('paper'));
    await maker.does(`${at}/facts/${m.id}`, { version: await version(), answer: 'yes', language: 'en', read_out: false, files: [signed.id] });
  }
  const loans = members.map((m) => ({ client_id: m.id, loan_id: newID(), account_id: m.account, later: [] }));
  await s.payout.does(`${at}/payout`, { version: await version(), members: loans });
  loans.forEach((l, i) => s.loans.push({ id: l.loan_id, office: b.id, officer, name: members[i].name }));
  return loans.map((l) => l.loan_id);
}

async function lends(s, b, n) {
  if (![3, 7, 10, 14, 17, 21, 24, 28].includes(n)) return;
  const m = s.clients.find((c) => c.office === b.id && !c.lent && !(b.group?.members ?? []).includes(c));
  if (!m) return;
  m.lent = true;
  await loan(s, b, { client: m.id, officer: m.officer, product: s.products.business, members: [{ ...m, amount: 5000 * between(2, 12) }], count: 6 * between(1, 3) });
}

// repays takes loan payments at the counter, from those who owe something.
async function repays(s, b, tellers) {
  const late = await s.users[b.officers[0]].all(`/loans?late=true&below=${b.id}&limit=50`);
  for (const l of late.reverse().slice(0, 4)) {
    // Those who are late for long, and who stay away from the group, do not come.
    if (chance() < 0.4 || Number(l.late) <= 0 || l.late_days > 15 || b.group?.members.some((m) => m.id === l.client.id)) continue;
    await one(tellers).does('/counter/loans', { loan_id: l.id, what: 'pay', amount: birr(Math.ceil(Number(l.late) * 20) / 20) });
  }
}

// special is what does not happen every day.
async function special(s, b, n, tellers) {
  const { users: u } = s;
  const bole = b.id === s.offices.Bole;
  const [officer, manager] = [u[b.officers[0]], u[b.manager]];
  const old = s.accounts_of[bole ? 'Bole' : 'Merkato'];
  if (bole && n === 9) {
    const m = s.clients.find((c) => c.office === b.id && !c.lent && !b.group.members.includes(c));
    m.lent = true;
    await loan(s, b, { client: m.id, officer: m.officer, product: s.products.business, members: [{ ...m, amount: 250000 }], count: 24, until: 'committee', income: 90000 });
  }
  if (bole && n === 4) {
    const a = old[3];
    await tellers[0].does('/counter/deposits', { account_id: a.id, amount: '60000.00' });
    await officer.put(`/accounts/${newID()}/opening`, { client_id: a.client, product_id: s.products.fixed, people: [], deposit: { amount: '50000', term: 12, on_end: 'pay_out', to_id: a.id } });
  }
  // Money by name: sent in one branch, and paid in the other on the next day.
  if (bole && n % 7 === 3) {
    const receiver = { name: 'Lulit Abera', phone: '0900000991', id_number: 'AA/4471-22' };
    await tellers[1].does('/remittances', { account_id: one(old).id, amount: '1500', seen: true, receiver });
    const { items } = await tellers[1].read('/remittances');
    s.sent = await tellers[1].read(`/remittances/${items[0].id}`);
  }
  if (!bole && n % 7 === 4 && s.sent) {
    await tellers[0].does(`/remittances/${s.sent.id}/payout`, { reference: s.sent.reference, name: 'Lulit Abera Tesfaye', id_type: 'Kebele ID', id_number: 'AA/4471-22', seen: true });
    s.sent = undefined;
  }
  if (bole && n === 11) {
    s.complaint = newID();
    await officer.put(`/complaints/${s.complaint}`, { client_id: old[5].client, came: 'branch', about: 'fee', way: 'sms', said: 'You took a fee twice', owner_id: manager.id, files: [] });
  }
  if (bole && n === 14) {
    const { complaint } = await manager.read(`/complaints/${s.complaint}`);
    await manager.does(`/complaints/${s.complaint}/answer`, { version: complaint.version, result: 'not_right', answer: 'We looked at your account with you. The fee was taken once.' });
  }
  if (bole && n === 23) await officer.put(`/complaints/${newID()}`, { client_id: old[9].client, came: 'phone', about: 'person', person_id: s.employees['biniam.haile'], way: 'phone', said: 'I waited two hours at the window', owner_id: manager.id, files: [] });
  if (n % 7 === 2 && n > 2) {
    const [l] = await officer.all(`/loans?late=true&below=${b.id}&limit=50`);
    if (l) {
      const { late } = await officer.read(`/late-loans/${l.id}`);
      await officer.does(`/late-loans/${l.id}/contacts`, { version: late.version, how: 'call', who: 'client', on: s.day, at: '10:30', said: 'The shop was closed for two weeks', amount: birr(Math.ceil(Number(l.late))), pay_on: plus(s.day, 4), remind: true });
    }
  }
}

// waiting leaves work for whoever opens the copy: each of these needs a yes.
async function waiting(s) {
  const { users: u } = s;
  const asks = async (who, method, path, body) => {
    const { status, said } = await who.asks(method, path, body);
    if (status !== 202) throw new Error(`${path} should wait: ${status} ${JSON.stringify(said)}`);
  };
  const b = s.branches.Bole;
  const [first, second] = s.accounts_of.Bole;
  const day = s.day;
  const m = s.clients.find((c) => c.office === b.id && !c.lent && !b.group.members.includes(c)) ?? s.clients[0];
  const id = await loan(s, b, { client: m.id, officer: m.officer, product: s.products.business, members: [{ ...m, amount: 20000 }], count: 12, until: 'checks' });
  const { version } = await u[m.officer].read(`/loan-applications/${id}`);
  await asks(u[m.officer], 'POST', `/loan-applications/${id}/approve`, { version, amounts: [{ client_id: m.id, amount: '20000' }], payout_on: day });
  await u['martha.assefa'].does('/counter/deposits', { account_id: first.id, amount: '30000.00' });
  await asks(u['martha.assefa'], 'POST', '/counter/withdrawals', { account_id: first.id, amount: '15000.00', seen: true });
  await asks(u['selam.girma'], 'PUT', `/accounts/${newID()}/opening`, { client_id: second.client, product_id: s.products.savings, people: [] });
  await asks(u['helen.desalegn'], 'POST', '/ledger/entries', { office_id: b.id, currency: 'ETB', date: day, debit: [{ account_id: s.accounts['54100'], amount: '4200.00' }], credit: [{ account_id: s.accounts['10200'], amount: '4200.00' }], comment: 'Rent of the branch' });
}

// proof reads the books in the end: debit is credit, and what the accounts and
// the loans of the clients say is what the ledger says.
async function proof(s, say) {
  const total = (list, field) => list.reduce((sum, x) => sum + Math.round(Number(x[field]) * 100), 0) / 100;
  const books = async (code) => Math.abs(Number((await s.abel.read(`/ledger/accounts/${s.accounts[code]}`)).balances[0].balance));
  const kinds = ['savings', 'fixed_deposit'];
  let savings = 0;
  for (const kind of kinds) savings += total(await s.abel.all(`/accounts?kind=${kind}&limit=100`), 'balance');
  const loans = total(await s.abel.all('/loans?limit=100'), 'balance');
  const { total: sum } = await s.abel.read(`/ledger/trial-balance?currency=ETB&from=${s.first}&until=${s.day}`);
  for (const [name, one, other] of [['debit and credit', Number(sum.end_debit), Number(sum.end_credit)], ['savings of clients', savings, await books('21100')], ['loans of clients', loans, await books('12100')]]) {
    if (Math.abs(one - other) > 0.001) throw new Error(`${name}: ${birr(one)} and ${birr(other)}`);
    say(`${name}: ${birr(one)}, the same in the books`);
  }
}
