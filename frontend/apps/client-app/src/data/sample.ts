/** Sample data of the preview. All people, companies and figures are made up. Amounts are in santim. */
import type { Day, Minor } from '@binas/format';
import type { IconName, LookName } from '@binas/ui-mobile';

/** The samples live on this day, so the figures always fit together. */
export const TODAY: Day = '2026-12-23';
export const TOMORROW: Day = '2026-12-24';
export const FIRST_DAY: Day = '2023-02-04';
export const PHONE = '+251 9•• ••• 247';
/** Smallest amount that stays on a savings account. */
export const MINIMUM: Minor = 50_00;

export type AccountId = 'day' | 'sav' | 'biz' | 'loan' | 'dep' | 'usd' | 'sch' | 'sha';
export type Account = {
  id: AccountId; name: string; product: string; number: string; tail: string; balance: Minor; currency: 'ETB' | 'USD';
  /** pay = can pay, fx = only for exchange, no = cannot pay */
  use: 'pay' | 'fx' | 'no'; why: string; look: LookName;
};
export const ACCOUNTS: Account[] = [
  { id: 'day', name: 'Everyday', product: 'Voluntary savings', number: '000000826', tail: '•••• 826', balance: 2459320_00, currency: 'ETB', use: 'pay', why: '', look: 'Gold' },
  { id: 'sav', name: 'Voluntary savings', product: 'Voluntary savings', number: '000000812', tail: '•••• 812', balance: 5618450_00, currency: 'ETB', use: 'pay', why: '', look: 'Sapphire' },
  { id: 'biz', name: 'My stall', product: 'Voluntary savings', number: '000000839', tail: '•••• 839', balance: 1301075_00, currency: 'ETB', use: 'pay', why: '', look: 'Emerald' },
  { id: 'loan', name: 'Small business loan', product: 'Loan', number: '000000457', tail: '•••• 457', balance: 36295_45, currency: 'ETB', use: 'no', why: 'A loan cannot pay', look: 'Midnight' },
  { id: 'dep', name: '12 month deposit', product: 'Fixed deposit', number: '000000640', tail: '•••• 640', balance: 4000000_00, currency: 'ETB', use: 'no', why: 'Locked until 1 Sep 2027', look: 'Pearl' },
  { id: 'usd', name: 'US dollar savings', product: 'Foreign currency savings', number: '000000844', tail: '•••• 844', balance: 1048120_00, currency: 'USD', use: 'fx', why: 'Only for exchange', look: 'Wine' },
  { id: 'sch', name: 'School fee deposit', product: 'Recurring deposit', number: '000000655', tail: '•••• 655', balance: 1500000_00, currency: 'ETB', use: 'no', why: 'Locked until 1 Sep 2027', look: 'Pearl' },
  { id: 'sha', name: 'Member shares', product: 'Shares', number: '000000903', tail: '•••• 903', balance: 2500000_00, currency: 'ETB', use: 'no', why: 'Shares cannot pay', look: 'Sapphire' },
];

export type CategoryId = 'food' | 'ride' | 'bill' | 'shop' | 'fam' | 'hea' | 'sch' | 'fun' | 'oth';
export type Category = { id: CategoryId; name: string; icon: IconName; limit: Minor; average: Minor };
export const CATEGORIES: Category[] = [
  { id: 'food', name: 'Food', icon: 'fork-knife', limit: 3000_00, average: 2780_00 },
  { id: 'ride', name: 'Transport', icon: 'car', limit: 1500_00, average: 1320_00 },
  { id: 'bill', name: 'Bills', icon: 'receipt', limit: 2000_00, average: 1610_00 },
  { id: 'shop', name: 'Shopping', icon: 'shopping-bag', limit: 4000_00, average: 3150_00 },
  { id: 'fam', name: 'Family', icon: 'users', limit: 5000_00, average: 3400_00 },
  { id: 'hea', name: 'Health', icon: 'heart-pulse', limit: 1000_00, average: 410_00 },
  { id: 'sch', name: 'School', icon: 'graduation-cap', limit: 2500_00, average: 2500_00 },
  { id: 'fun', name: 'Fun', icon: 'gamepad-2', limit: 0, average: 240_00 },
  { id: 'oth', name: 'Other', icon: 'ellipsis', limit: 0, average: 60_00 },
];
export const category = (id: CategoryId) => CATEGORIES.find((c) => c.id === id)!;

export type Line = { id: string; account: AccountId; day: Day; time?: string; icon: IconName; title: string; note: string; amount: Minor; category?: CategoryId; reference: string; hold?: boolean };

const raw: Partial<Record<AccountId, string>> = {
  day: `2026-12-22|fork-knife|Food company|Food|-24000
2026-12-21|car|Ride 58102|Transport|-21000
2026-12-20|shopping-bag|Market stall, Bole|Shopping|-172000
2026-12-19|gamepad-2|Games|Fun|-15000
2026-12-18|fork-knife|Market, Merkato|Food|-86000
2026-12-17|car|Ride 57960|Transport|-18500
2026-12-14|receipt|Home water|Bills|-38000
2026-12-13|user|From Eden Gebre|Transfer|150000
2026-12-12|fuel|Fuel|Transport|-62000
2026-12-11|fork-knife|Market, Merkato|Food|-75000
2026-12-10|shopping-bag|Shop order|Shopping|-118000
2026-12-09|wifi|Internet|Bills|-62000
2026-12-08|heart-pulse|Pharmacy|Health|-32000
2026-12-07|repeat|From My stall|Own transfer|300000
2026-12-05|user|Eden Gebre|Family|-120000
2026-12-04|bus|Bus|Transport|-15000
2026-12-03|fork-knife|Food company|Food|-50000
2026-12-01|graduation-cap|School fee, December|School|-250000
2026-11-30|percent|Interest|7% a year|1432000
2026-11-25|receipt|Salary, Selam Flour Mill|November|777000
2026-11-20|fork-knife|Market, Merkato|Food|-278000
2026-11-08|user|Eden Gebre|Family|-340000
2026-11-05|graduation-cap|School fee, November|School|-250000
2026-10-31|percent|Interest|7% a year|1435000
2026-10-25|receipt|Salary, Selam Flour Mill|October|777000
2026-10-18|fork-knife|Market, Merkato|Food|-278000
2026-10-05|user|Eden Gebre|Family|-340000
2026-10-03|graduation-cap|School fee, October|School|-250000
2026-09-30|percent|Interest|7% a year|1418000`,
  sav: `2026-12-21|arrow-down-to-line|Deposit|Bole branch|200000
2026-12-15|hand-coins|Loan payment|Loan •••• 457|-550080
2026-11-30|percent|Interest|7% a year|3264000
2026-11-24|arrow-down-to-line|Deposit|Bole branch|600000
2026-11-12|arrow-up-from-line|Withdrawal|Bole branch|-150000
2026-10-31|percent|Interest|7% a year|3258000
2026-10-20|arrow-down-to-line|Deposit|Bole branch|300000
2026-09-30|percent|Interest|7% a year|3243000`,
  biz: `2026-12-19|qr-code|Paid with your QR code|2 clients|65000
2026-12-07|repeat|To Everyday|Own transfer|-300000
2026-12-04|qr-code|Paid with your QR code|5 clients|218000
2026-11-30|percent|Interest|7% a year|756000
2026-11-28|truck|Adama Grain Supply|Goods|-90000`,
  usd: `2026-11-30|percent|Interest|1% a year|87000
2026-11-02|banknote|From exchange|Rate 151.20|5000`,
  loan: `2026-12-15|hand-coins|Payment 5|principal 4,883.12, interest 617.68|-488312
2026-11-15|hand-coins|Payment 4|principal 4,810.96, interest 689.84|-481096
2026-10-15|hand-coins|Payment 3|principal 4,739.86, interest 760.94|-473986
2026-09-15|hand-coins|Payment 2|principal 4,669.81, interest 830.99|-466981
2026-08-15|hand-coins|Payment 1|principal 4,600.80, interest 900.00|-460080
2026-07-15|landmark|Loan paid out|Bole branch|6000000`,
  dep: '2026-09-01|lock-keyhole|Deposit opened|12 months, 10% a year|400000000',
  sch: `2026-12-01|repeat|Monthly saving|From Everyday|50000000
2026-11-01|repeat|Monthly saving|From Everyday|50000000
2026-10-01|repeat|Monthly saving|From Everyday|50000000`,
};
/** Newest first. */
export const LINES: Line[] = (Object.keys(raw) as AccountId[])
  .flatMap((account) => raw[account]!.split('\n').map((row, i): Line => {
    const [day, icon, title, note, amount] = row.split('|') as [Day, IconName, string, string, string];
    return { id: `${account}${i}`, account, day, icon, title, note, amount: Number(amount), category: CATEGORIES.find((c) => c.name === note)?.id, reference: title.startsWith('Ride') ? 'BC-2112-003871' : title === 'Loan payment' ? '91402' : String(91890 - i * 7) };
  }))
  .sort((a, b) => (a.day < b.day ? 1 : a.day > b.day ? -1 : 0));

/** Due day, amount, what is left after it. */
export const SCHEDULE: { day: Day; amount: Minor; left: Minor }[] = [
  ['2026-08-15', 550080, 5539920], ['2026-09-15', 550080, 5072939], ['2026-10-15', 550080, 4598953], ['2026-11-15', 550080, 4117857], ['2026-12-15', 550080, 3629545], ['2027-01-15', 550080, 3133908],
  ['2027-02-15', 550080, 2630837], ['2027-03-15', 550080, 2120220], ['2027-04-15', 550080, 1601943], ['2027-05-15', 550080, 1075892], ['2027-06-15', 550080, 541950], ['2027-07-15', 550079, 0],
].map(([day, amount, left]) => ({ day, amount, left }) as { day: Day; amount: Minor; left: Minor });
export const LOAN_PRINCIPAL: Minor = 60000_00;

export type Person = { id: string; name: string; number: string; office: string; limit: Minor; kind: 'Savings' | 'Loan' };
export const PEOPLE: Person[] = [
  { id: 'bw', name: 'Bekele Worku', number: '000000690', office: 'Bole', limit: 10000_00, kind: 'Savings' },
  { id: 'eg', name: 'Eden Gebre', number: '000000713', office: 'Bole', limit: 5000_00, kind: 'Savings' },
];

/** Most a client can send to others in a day, and what the samples already used. */
export const DAY_LIMIT: Minor = 50000_00;
export const DAY_USED: Minor = 44000_00;
export const SEND_FEE: Minor = 2_00;
export const BANK_FEE: Minor = 10_00;

export type BillKind = 'power' | 'water' | 'school' | 'internet' | 'airtime' | 'tv' | 'taxes' | 'other';
export type Biller = { id: BillKind; label: string; title: string; company: string; ask: string; hint: string; icon: IconName; bill?: Minor; saveAs: string; category: CategoryId };
export const BILLERS: Biller[] = [
  { id: 'power', label: 'Power', title: 'Power bill', company: '[Power company]', ask: 'Meter number', hint: '8 to 12 digits', icon: 'lightbulb', bill: 640_00, saveAs: 'Home power', category: 'bill' },
  { id: 'water', label: 'Water', title: 'Water bill', company: '[Water company]', ask: 'Customer number', hint: '6 to 12 digits', icon: 'droplets', bill: 380_00, saveAs: 'Home water', category: 'bill' },
  { id: 'school', label: 'School', title: 'School fee', company: '[School]', ask: 'Student number', hint: '4 to 12 digits', icon: 'graduation-cap', bill: 2500_00, saveAs: 'School fee', category: 'sch' },
  { id: 'internet', label: 'Internet', title: 'Internet bill', company: '[Internet company]', ask: 'Service number', hint: '6 to 12 digits', icon: 'wifi', bill: 620_00, saveAs: 'Home internet', category: 'bill' },
  { id: 'airtime', label: 'Airtime', title: 'Airtime', company: '[Phone company]', ask: 'Phone number', hint: '9 or 10 digits', icon: 'smartphone', saveAs: 'My phone', category: 'bill' },
  { id: 'tv', label: 'TV', title: 'TV bill', company: '[TV company]', ask: 'Card number', hint: '6 to 12 digits', icon: 'tv', bill: 350_00, saveAs: 'Home TV', category: 'bill' },
  { id: 'taxes', label: 'Taxes', title: 'Taxes', company: '[Tax office]', ask: 'Tax number', hint: '10 digits', icon: 'landmark', bill: 1200_00, saveAs: 'My taxes', category: 'oth' },
  { id: 'other', label: 'Other', title: 'Other bill', company: '[Company]', ask: 'Customer number', hint: '4 to 12 digits', icon: 'ellipsis', saveAs: 'Other bill', category: 'oth' },
];

export type MiniCategory = 'Travel' | 'Shops' | 'Equb' | 'Donate' | 'Other';
export type MiniApp = { name: string; icon: IconName; tint: string; company: string; group: MiniCategory; order: string; price: Minor; category: CategoryId; isNew?: boolean; closed?: boolean };
const m = (icon: IconName, name: string, tint: string, company: string, group: MiniCategory, order: string, price: Minor, cat: CategoryId, more: Partial<MiniApp> = {}): MiniApp => ({ icon, name, tint, company: `[${company}]`, group, order, price, category: cat, ...more });
export const MINI_APPS: MiniApp[] = [
  m('car', 'Ride', '#143A94', 'Ride company', 'Travel', 'Ride 58214', 185_00, 'ride'),
  m('bus', 'Bus', '#0B6E5B', 'Bus company', 'Travel', 'Bus ticket 1207', 45_00, 'ride', { isNew: true }),
  m('bed-double', 'Hotel', '#0B5D44', 'Hotel company', 'Travel', 'One night, room 12', 1600_00, 'fun'),
  m('ticket', 'Tickets', '#3538A5', 'Ticket company', 'Travel', 'Concert, 2 seats', 600_00, 'fun'),
  m('fuel', 'Fuel', '#4A5B7C', 'Fuel company', 'Travel', '', 0, 'ride', { closed: true }),
  m('shopping-bag', 'Shop', '#0C5A94', 'Shop company', 'Shops', '', 0, 'shop'),
  m('fork-knife', 'Food', '#A34A00', 'Food company', 'Shops', 'Lunch for two', 420_00, 'food'),
  m('heart-pulse', 'Pharmacy', '#9B1C3B', 'Pharmacy company', 'Shops', 'Order 3318', 260_00, 'hea'),
  m('book-open', 'Books', '#27507F', 'Book company', 'Shops', 'Two school books', 340_00, 'sch', { isNew: true }),
  m('coins', 'Equb', '#8A5A00', 'Equb company', 'Equb', 'Round 7, December', 1000_00, 'fam'),
  m('users-2', 'Family Equb', '#7A4420', 'Second Equb company', 'Equb', 'Round 3, December', 500_00, 'fam', { isNew: true }),
  m('baby', 'Children', '#B23A1E', 'Children charity', 'Donate', 'Gift for children', 100_00, 'oth'),
  m('stethoscope', 'Health aid', '#0B6B4F', 'Health charity', 'Donate', 'Gift for health', 100_00, 'oth'),
  m('trees', 'Trees', '#3A6B1E', 'Forest charity', 'Donate', 'Ten young trees', 150_00, 'oth', { isNew: true }),
  m('school', 'School aid', '#1D4ED8', 'School charity', 'Donate', 'Gift for a school', 200_00, 'oth', { isNew: true }),
  m('graduation-cap', 'Courses', '#5B2DA8', 'Course company', 'Other', 'English, level 1', 450_00, 'sch', { isNew: true }),
  m('newspaper', 'News', '#44546F', 'News company', 'Other', 'One month of news', 60_00, 'fun'),
  m('gamepad-2', 'Games', '#96246F', 'Game company', 'Other', 'Game credit', 150_00, 'fun', { isNew: true }),
];
export const NEW_APPS = ['Bus', 'Family Equb', 'School aid', 'Trees', 'Courses', 'Games', 'Books'].map((n) => MINI_APPS.find((x) => x.name === n)!);

export type Product = { id: string; name: string; price: Minor; unit: string; shop: string };
const p = (id: string, name: string, birr: number, unit: string, shop: string): Product => ({ id, name, price: birr * 100, unit, shop });
export const PRODUCTS: Product[] = [
  p('coffee', 'Roasted coffee', 420, '500 g', 'Coffee and honey'), p('honey', 'Forest honey', 560, '1 kg', 'Coffee and honey'), p('green', 'Green coffee', 610, '1 kg', 'Coffee and honey'),
  p('teff', 'Teff flour', 650, '5 kg', 'Spices and grain'), p('berbere', 'Berbere', 380, '500 g', 'Spices and grain'), p('lentils', 'Red lentils', 210, '1 kg', 'Spices and grain'),
  p('phone', 'Smartphone', 12900, '128 GB', 'Phones and sound'), p('ear', 'Headphones', 1850, 'Wireless', 'Phones and sound'), p('power', 'Power bank', 1450, '20,000 mAh', 'Phones and sound'),
  p('basket', 'Woven basket', 980, '40 cm', 'Home and craft'), p('pot', 'Coffee pot', 450, 'Clay, 1 l', 'Home and craft'), p('lamp', 'Table lamp', 1250, '45 cm', 'Home and craft'),
  p('scarf', 'Cotton shawl', 1100, '2 m', 'Clothes and bags'), p('bag', 'Leather bag', 2400, 'Brown', 'Clothes and bags'), p('sun', 'Sunglasses', 690, 'UV 400', 'Clothes and bags'),
];
export const product = (id: string) => PRODUCTS.find((x) => x.id === id)!;
export type ShopGroup = 'Food' | 'Phones' | 'Home' | 'Clothes';
export const SHOPS: { name: string; where: string; face: string; group: ShopGroup }[] = [
  { name: 'Coffee and honey', where: '2 stores, Bole', face: 'coffee', group: 'Food' }, { name: 'Spices and grain', where: '1 store, Merkato', face: 'berbere', group: 'Food' },
  { name: 'Phones and sound', where: '3 stores, Bole', face: 'ear', group: 'Phones' }, { name: 'Home and craft', where: '1 store, Piassa', face: 'basket', group: 'Home' },
  { name: 'Clothes and bags', where: '2 stores, Bole', face: 'bag', group: 'Clothes' },
];
export const DELIVERY: Minor = 80_00;

/** What 1 unit costs in ETB, in hundredths: the client buys at `sell` and sells at `buy`. */
export const RATES = [
  { code: 'USD', name: 'US dollar', buy: 150_00, sell: 153_00 }, { code: 'EUR', name: 'Euro', buy: 165_00, sell: 168_30 },
  { code: 'GBP', name: 'British pound', buy: 190_00, sell: 193_80 }, { code: 'KES', name: 'Kenya shilling', buy: 1_15, sell: 1_18 },
];
