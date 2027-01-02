# What works today

| Piece | State |
|---|---|
| 1A Project base | Ready |
| 1B Vault and audit trail | Ready |
| 1C Office portal frame | Ready |
| 1D Institution and offices | Ready |
| 1E Messages and codes | Ready |
| 1F Users and sign in | Ready |
| 1G Roles and access | Ready |
| 1H Maker and checker | Ready |
| 1I Ledger | Ready |
| 1J Account numbers | Ready |
| 1K Products and rules | Ready |
| 1L Day end | Ready |
| 1M Reports | Ready |
| 1N Import of old data | Ready |
| 1O Door for other systems | Ready |
| 1P Secrets vault (page) | Ready |
| 1P Servers and recovery | Ready, proven in containers only |
| 1Q Setup wizard | Ready |
| 2A Interest, fees and schedules | Ready; accounts and loans use it from 2C on |
| 2B Clients and identity | Ready |
| 2C Savings, deposits and shares | Ready |
| 2D Limits and client blocks | Ready; the counter, loans and the client app use them when they come |
| 2E Loan applications | Ready until the client accepts |
| 2E Loan accounts | Ready |
| 2J Reports by time, kept reports and ready reports | Ready |
| 2F Branch portal, the frame | Ready |
| 2F Cash and drawers | Ready |
| 2F The counter | Ready for savings, loan payments and money sent by name |
| 2G Branch manager | Ready |
| 2I Closing and statements, the first half | Done, with the matching of bank statements |

## 1A Project base

| Criterion | Proven by | Limits |
|---|---|---|
| A11.2 the same request sent ten times is done once and gets the same answer | `platform/change`: ten one after the other and ten at the same moment, on PostgreSQL | With a sample payment, and with ledger entries in 1I |
| A11.9 no release while a money or permission test fails; test copies have no real data | `.github/workflows/checks.yml`; `core/internal/app`: a test program refuses live data | Release images are not stored anywhere yet |
| One server at a time, with a way back | `tests/end-to-end/release_test.sh`: no request lost in a good release, two bad releases go back by themselves | Only reading requests; the load test is in 2L |

Not there yet, on purpose:

- **Encryption between the servers** and the second site are in 1P. The Docker
  setup here is for dev, test and training. A live setup is refused without an
  encrypted database connection.

## 1B Vault and audit trail

| Criterion | Proven by | Limits |
|---|---|---|
| A10.6 a secret changes without a stop | `platform/vault`: a program works on while its database login changes three times; `tests/end-to-end/vault_test.sh`: a new data key on running servers | |
| A10.7 personal data is not readable in a copy of the database | `platform/personal`; old values open after both keys were changed | There is no personal data yet. The first is a staff phone number in 1F |
| A10.8 the trail shows who, what, when and the values before and after | `platform/audit`; the database refuses a change without a line | The screen is in 1G |
| A10.10 nobody can change the trail unseen | `platform/audit`: seven kinds of tampering by the database administrator are found, also a cut off end; refused attempts are found in the server log | Found by the daily check, not at once. The message to people comes later; now it is an alert in the log |
| R33 no money without the Vault | `platform/vault`: money stops after the set time | The first money movement is in 1I |
| The Vault closed, or lost and back from its backup | `tests/end-to-end/vault_test.sh` | One Vault, in containers. The live setup with three Vaults and five key holders is in 1P |

## 1C Office portal frame

There are no acceptance criteria for this piece. What was tried, in a real
browser at computer and phone size (`frontend/apps/office-portal/tests`):

- the menus of the approved design, the switch between the four kinds of work,
  page tabs and the search of the menu, also with the keyboard only;
- lists that become cards on a phone, and a field that finds one of 800 offices;
- the automatic accessibility check (WCAG 2.2 AA) on three pages finds nothing;
- a script that is slipped into a page does not run;
- in containers behind the entry, with a new release while pages are opened.

Limits:

- Pages that are not built say which piece brings them. In live they are hidden.
- The search finds pages only. Clients and accounts come with their pieces.
- All texts are English.

## 1D Institution and offices

| Criterion | Proven by | Limits |
|---|---|---|
| A5.2 a new country or currency without a new version; an office takes the rules of its country | `core/internal/app/organisation_test.go`: Kenya with its shilling is added, and the same Saturday payment falls due on another day than in Ethiopia; also from the screen in `frontend/apps/office-portal/tests/organisation.spec.ts` | |
| A22.1 a level can be renamed or added; a branch moves on a date | same files: a region between head office and districts, a move that starts on its date and keeps the old district for earlier dates | Limits of a district come with limits, in a later stage. They will use the function `organisation.office_and_above` |
| A5.8 an office that still has something is not closed, and the answer names it: clients, groups, accounts, shares, loans, applications, guarantees, drawers and the money in the vault | `TestAnOfficeThatIsNotEmpty`, `TestOfficesWithClients` | Other balances of the office in the ledger, such as rent paid in advance, are not looked at. Payments on a holiday: see 2A |
| Size | 840 offices and 10,000 staff, read page by page | The load test is in 2L |

Also there: staff with a sealed phone number that can be searched, funds, payment
types, working days, holidays for an office and all offices below it, switches.

Limits:

- **No tax and pension rates** are filled in for Ethiopia. The adviser of the
  institution must confirm them. ID formats are empty for the same reason.
- Several institutions on one system (feature 5.22) are made on the server, with
  `deploy/vault/institution.sh`, own database and own keys. Nobody inside an
  institution sees the others, so the menu has no page for it.
- Copies made before 1D must be made again with `deploy/environments/new-copy.sh`.

## 1E Messages and codes

A second program, `backend/message`, with its own database. It sends what the
core tells it to and reports what became of it.

| Criterion | Proven by | Limits |
|---|---|---|
| A5.18 the second way is used when the first fails; "delivered" only when the company reports it. Each text in the language of the person (part of A5.17) | `message/internal/app`, `core/internal/app/messages_test.go` with both real programs, `frontend/apps/office-portal/tests/messages.spec.ts` | A changed text waits for a second person since 1H. SMS and email only: push and the inbox in the app come with the client app; the inbox for staff in 1F. Only English starting texts |
| A5.15 a test can be sent through each connection | `core/internal/app/messages_test.go` | |
| Feature 5.24: a hook tells another system about an event, signed and in order | `core/internal/app/messages_test.go`, `message/internal/app` | Web only |
| Codes: 6 digits, 5 minutes, only the newest, 5 wrong tries, 6 an hour that were not used | `core/internal/app/messages_test.go` | The sign in that uses them is 1F |
| The core works on without the message program | `tests/end-to-end/message_test.sh`, on real containers | |

Limits:

- **No real SMS company was tried.** The connection for one is built and tested
  against a made up company. A company with another form needs a small adapter.
- **The test sender** shows the text and the code instead of sending. It is off
  unless `BINAS_TEST_SENDER=on`, and a live program refuses to start with it.
- "Delivered" is known only from a company that reports it. Mail never does.
- Bulk notices come in stage 3, texts about payments with their pieces.
- Passwords of services are written in the Vault, not on a screen.
- Copies made before 1E must be made again with `new-copy.sh`.

## 1F Users and sign in

Server tests: `core/internal/app/access_test.go`. Screens, in a real browser with
the real programs: `frontend/apps/office-portal/tests/access.spec.ts` and
`sign-in.setup.ts`. Whole copy behind the entry: `tests/end-to-end/message_test.sh`.

| Criterion | What is proven | Limits |
|---|---|---|
| A10.4 | A password alone opens nothing; five wrong tries lock for 30 minutes; an administrator ends a session, and its open page closes at once | |
| A10.5 | An address outside the list of networks is refused, and nobody can lock themselves out | Registered phones for the field app come with that app. The rules "tellers only from the branch" are in 1G |
| A10.9 | Locked user, new administrator, Vault away and audit trail damaged: told in the portal and by email or SMS | "Many records exported" comes with exports (1N). "Sign in from a new country" is not built: it needs a list of addresses from a company. A new browser is told to the user instead |
| A10.12, A10.13 | Codes by SMS without ever linking an app; the app can be made a duty; a code works once | The app codes were checked with the values of the standard (RFC 6238), **not with a real Google Authenticator** |
| A10.14 | Recovery codes work once; unlinking ends all sessions and tells the user | With a second person since 1H |
| A10.16 | Password changed with the old one and a new code; other sessions end, the user gets a message | |
| A10.17, A10.18 | A code of 8 digits opens the choice of a new password; the same answer for an unknown name; administrators cannot use it alone | With a second person since 1H |
| A10.19 | The old number gets a message, the new one cannot reset for 24 hours | With a second person since 1H |

Limits:

- **Real SMS** waits for a company. Test copies show the code on the screen.
- In a copy on one computer the network address of everybody is that of Docker.
- The tabs for company users and online clients come with those portals, and
  emergency access came with 1G.
- The screen "Secrets vault" moved to 1P, where the live Vault is set up.
- Copies made before 1F must be made again with `new-copy.sh`.

## 1G Roles and access

Server tests: `core/internal/app/roles_test.go`. Screens in a real browser with
the real programs: `frontend/apps/office-portal/tests/access.spec.ts`.

| Criterion | What is proven | Limits |
|---|---|---|
| A10.1 | A new role is made on a screen, gets rights, and works at once. Nobody gives a right that they do not have | |
| A10.2 | An action outside the offices, the working hours or the network of the role is refused, and a role stops after its last day | The limit by amount can be set through the API but nothing uses it: no piece moves money yet (1I) |
| A10.8 | The audit trail has a screen: who, what, when, values before and after, tries that were refused, a CSV file | At most 92 days at once and 100,000 lines in a file |
| A10.11 | Roles that nobody confirmed by the last day end. Emergency access needs two other people and ends by itself | |
| A10.20 | After a cell goes from "make" to "see", the next click is refused without a new sign in | With a second administrator since 1H |
| A10.21 | New roles and new actions start with no rights; two rights that do not fit give a warning or are refused; an older version can be used again | With a second person since 1H |
| A5.16 | The rights of a user reach only the own institution, office or offices below | |

Limits:

- No pair of rights "that do not fit together" is set at the start. The
  institution decides which.
- The starting roles (Teller, Supervisor, Accountant and so on) are a suggestion.
  Their rights grow with the pieces that bring their work.
- "Only the clients of this loan officer" and "sees the full ID number" come with
  the clients.
- The matrix for company users comes with the corporate portal.
- Copies made before 1G must be made again with `new-copy.sh`.

## 1H Maker and checker

Proven by `core/internal/app/approvals_test.go` on PostgreSQL and the Vault, and
on the screens by `frontend/apps/office-portal/tests/approvals.spec.ts`, on a
computer and on a phone.

| Criterion | What is proven | Limits |
|---|---|---|
| A10.3, A25.1 | Every action of the list is read from the program itself: a new one without a checker fails the tests. Nothing changes before the yes, through the screen or the API | Only the office portal exists; other portals use the same door |
| A25.2 | The own request is refused with two roles, as a stand in, and with a second user of the same member of staff | |
| A25.3, A5.17 | A rule for one office, by amount, with up to three people, counts from its start time, and waits for a checker itself | Since 1I the amount of an entry by hand counts. Rules by product and risk come with the products (1K) |
| A25.4 | There is no switch for the checker | The cash withdrawal at the counter comes in 2F |
| A25.6 | The page of the checker hears of a request at once; old and new values; reject and send back need a reason | |
| A25.7 | When a record changed meanwhile, the approval is refused and says why | Balance, limits and blocks come with the accounts |
| A25.8 | A corrected request needs a new approval; one taken back can never be approved | Held money comes with the accounts (2C) |
| A25.9 | Reminder, then a higher office, then the end; all times are settings | |
| A25.10 | The report has the same numbers as the audit trail | |
| 5.21 | Color and logo of the institution, seen by everybody after the approval | |

Limits:

- A change of a user who is one of only two administrators finds no checker.
  Have three.
- A request cannot carry papers yet. That comes with the clients (2B).
- Tiles for each role on the home page come with 1N.
- When somebody who said yes to a request for two people loses the right, that
  yes no longer counts, and the request may wait until it ends or is taken back.
- Copies made before 1H must be made again with `new-copy.sh`.

## 1I Ledger

| Criterion | Proven by | Limits |
|---|---|---|
| A4.1 an entry is saved only when debit and credit are equal; accounts for debit only, credit only or no entries by hand are respected | `core/internal/app/ledger_test.go`, also directly against the database without the program; `frontend/apps/office-portal/tests/ledger.spec.ts` | |
| A4.2 an account with entries cannot be deleted; an activity needs an account before it is used | same files | Eight activities so far. Each piece that books something adds its own |
| A4.3 opening balances are booked only when both sides are equal | same files | One office and one currency at a time. A list from a file comes in 1N |
| A11.1 one million payments at once leave debit equal to credit, without a rounding loss | `TestManyPaymentsAtOnce` with `TEST_PAYMENTS=1000000`. Each change runs it with fewer payments. Figures in `decisions/0009-ledger.md` | On the test machine. The load test on real servers is in 2L |
| The screens and the heavy work do not take each other's place | The core runs in two groups from the same program: `core-a` and `core-b` answer screens, `core-worker` does the heavy work, each with own processor, memory and database connections | The heavy work so far is adding up. The day end comes in 1L |

Limits:

- **The chart of accounts is a sample.** The institution gives its own before
  the first real entry.
- An entry by hand is dated on any day that is not closed (2I).
- There are no exchange rates yet, so an amount in another currency needs the
  checker for the largest amounts.
- The trial balance and the reports for the authority come in 1M.
- Copies made before 1I must be made again with `deploy/environments/new-copy.sh`.

## 1J Account numbers

| Criterion | Proven by | Limits |
|---|---|---|
| A21.1 a format is saved only when its parts add up to its length and it has room for the planned accounts | `core/internal/numbers/shape_test.go`, `core/internal/app/numbers_test.go`, `frontend/apps/office-portal/tests/numbers.spec.ts` | |
| A21.2 one wrong digit is found by the check digit; 001, 01, 0000812 gives 0010100008126 | `core/internal/numbers/shape_test.go` tries every wrong sign at every place, with Luhn and with mod 97 | |
| A21.3 a new format counts for new accounts only; the old number still finds the account; no number is used twice | `core/internal/app/numbers_test.go`, also with many accounts at the same moment, and directly against the database | With sample records. The first real clients and accounts come in stage 2 |

Limits:

- The warning "few numbers left" is on the page Account numbers. It is not sent
  as a message.
- Digits are hidden by the setting where accounts are shown. No page shows
  accounts yet.
- Copies made before 1J must be made again with `deploy/environments/new-copy.sh`.

## 1K Products and rules

| Criterion | Proven by | Limits |
|---|---|---|
| A5.4 a product is active only with all its ledger accounts; a change makes a new version | `core/internal/app/products_test.go`; an account in use cannot be switched off | |
| A5.5 a charge, tax, credit rule or product has a start date and is active only after somebody tried it on a sample account | `core/internal/app/products_test.go`: the server works out the test again and refuses another result; `frontend/apps/office-portal/tests/products.spec.ts` | The second person reads the figures of the test, not every installment |
| A5.12 an extra field appears without a new version of the program | the same two files, with fields for offices and employees | It shows on the page of the office or employee and in the list of offices. Reports come in 1M; clients and loans show their fields in stage 2 |
| Interest of the tests | `core/internal/calculation`; figures worked out apart from the program | The known results of an accountant come in 2A |

Limits:

- These are settings. No loan, savings account or share exists yet; stage 2
  uses them.
- The test of a loan says so when it leaves something out: grace, a down
  payment and charges that come later, such as a late fee.
- Not in the forms: interest refund, income that is added to the loan, and buy
  down fees. Loan types (2E) and account types (2C) keep their place in the menu.
- The percentages of the provisioning criteria are samples (2I). Compliance must
  confirm them.
- The connection to a credit bureau and its password are not on this page.
- Copies made before 1K must be made again with `deploy/environments/new-copy.sh`.

## 1L Day end

| Criterion | Proven by | Limits |
|---|---|---|
| A5.13 jobs run in the set order; a failed job starts again without doing anything twice | `core/internal/app/jobs_test.go`: the database refuses to open finished work again, and to end a day twice | |
| A11.3 a day end that stopped in the middle goes on and gives the same result | `core/internal/app/jobs_test.go`: 4,200 accounts, stopped four times, then two servers at once: each account has its interest once | With a sample step for interest; the real ones come in stage 2 |
| A5.15 (part) nobody moves the business date by hand | The database lets it move only one day at a time, and no screen or address sets it | |
| One bad account stops nobody else | It is listed with the reason, the others go on | It is locked for payments when the accounts come (2C) |
| The date stays when the books do not fit | `core/internal/app/jobs_test.go`: a changed balance stops the night and alerts the administrators | |

- Two of the eight steps work: the check of the ledger and the business date.
  The other six are empty places and say with which part they come.
- Clients pay while the day ends. On the small test machine, with 8 at once:
  538 payments a second alone, 156 beside the day end, none refused, the slowest
  0.28 seconds. The machine does both the payments and the day end, about 840
  accounts a second. The two hours for 10 million accounts and the 1,700
  payments a second are **not proven**; the load test on real servers is in 2L.
- The check of the ledger takes frozen sums for closed days (2I). It still reads
  every line of the client accounts. That grows with the years; before 2L
  it needs sums of closed months.
- "Run again" was tested through the core, not in a browser.
- Copies made before 1L must be made again with `deploy/environments/new-copy.sh`.

## 1M Reports

| Criterion | Proven by | Limits |
|---|---|---|
| A5.14 a report, letter or dashboard is made and given to chosen roles | `core/internal/app/reports_test.go`; from the screen in `frontend/apps/office-portal/tests/reports.spec.ts` | The query is written by hand, in SQL |
| A5.19 a new report cannot change data, stops after 2 minutes, shows only the offices of the role, and waits for a second person | `report/internal/query/read_test.go`: refused queries; `core/internal/app/reports_test.go`: on the database, with a branch manager who sees only the own branch | |
| R84 every report that is opened, printed or exported is written down; a file carries its number and maker | the same tests, and the tab "Made and exported" | |
| R85, R86 a report says its days and when it was made, and when a day can still change; its totals fit the ledger | `core/internal/app/reports_test.go` | |
| Reports fail alone | `tests/end-to-end/message_test.sh`: without the report program the core works on | |

There are eleven reports: trial balance, balance sheet, income statement, general
ledger, journal, result, largest expenses, offices and staff, open offices, staff
by district, and an employment letter. Reports on clients, loans and savings come with them.

- Excel and CSV files made on the spot have at most 20,000 rows. More, kept files
  and sending by time: see 2J.
- PDF is made by the print window of the browser.
- The message to compliance about files with more than 5,000 rows comes in 1N.
- Reports read the main database, at most four at once. On the live servers they read its copy (1P).
- The balance sheet adds up all days since the beginning. Before 2L it needs sums of closed months.
- Who approves a report reads the query in the request, but does not try it there.
- Copies made before 1M must be made again with `deploy/environments/new-copy.sh`.

## 1N Import of old data

| Criterion | Proven by | Limits |
|---|---|---|
| A5.10 an import shows each wrong line with the reason; the good lines can be loaded alone | `core/internal/app/imports_test.go`, `frontend/apps/office-portal/tests/imports.spec.ts` | Offices, employees, chart of accounts, charges, products, opening balances and journal entries. Persons, companies, groups and members came with 2B. Savings, loans, shares and guarantors come with their pieces |
| A11.8 after the import, the number of accounts and all balances equal the old system | `core/internal/app/imports_test.go`: old system, file and books beside each other, read again from the books | For the ledger. Balances of clients follow with their accounts in stage 2 |
| A server stops in the middle | `core/internal/app/imports_test.go`: the import goes on, and no row is there twice | |
| R88 compliance is told about a large export | `core/internal/app/imports_test.go` | The second person above 20,000 rows comes with larger files in 2J |

Limits:

- A small test machine takes about 100 members of staff a second, first for the
  trial and then for the import. Clients have a faster way (2B); accounts and
  loans get it with 2C and 2E.
- Users are not imported. Each new user gets a code by SMS, so somebody adds
  them when they start.
- Tables inside a product, for example rates by amount, are filled in on its page.
- Journal entries go back to the first open day, like entries by hand. What is older belongs in
  the opening balances.

## 1O Door for other systems

| Criterion | Proven by | Limits |
|---|---|---|
| A11.6 a system with its own key can use only its allowed services | `TestAgreementOfASystem` asks every operation of the core with a key: those in the documentation of the system answer, all others are refused. `TestOtherSystems`, `TestKeysOfOtherSystems`, browser test `systems.spec.ts` | Stage 1 has offices, staff, products, books and reports. Clients, accounts and payments join the same door when they are built |
| A11.6 the documentation agrees with the real answers | Every answer in all tests of the core is compared with the agreement (`agreement_test.go`), also the values in an address. The test run fails when an operation never gave a good answer | |

What else is there: a key is shown once and only its fingerprint is saved; two
keys at a time for a change without a stop; a stop works at once; own network
addresses and own number of requests a minute; a warning 14 days before a key
ends; the page Services and a file for developers; `docs/guides/other-systems.md`.

Limits:

- No real other system was connected yet.
- The number of requests a minute is counted on each server, so with two servers
  a system can get up to twice as many.
- Roles that exist already do not get the new rights by themselves. In a system
  that was installed before 1O an administrator gives them in the role matrix.
- Copies made before 1O must be made again with `deploy/environments/new-copy.sh`.

## 1P Secrets vault (page)

| Criterion | Proven by | Limits |
|---|---|---|
| A10.6 a secret changes without a stop | `TestSecretsOfTheMessageProgram`: hooks are signed with the new key after the approval and with the old one before it. `TestEncryptionKeysAndDates`: a new version of all three keys on running programs, and data from before still opens | With a test hook. No real SMS company or mail server was used |
| A10.6 nobody can read a secret on a screen | `TestSecretsOfTheMessageProgram`: the core gets "no" when it reads the secret, cannot write over it, and the value is not in the audit trail, the events or the tables of secrets. No operation answers with a value. Browser test `secrets.spec.ts` | Who read a secret is only in the record of the Vault itself |

What else is there: who may do what, the changes from the audit trail, a
reminder 14 days before a date, use the one before again.

Limits:

- An installation from before needs `deploy/vault/institution.sh` once more, and
  its roles get the new rights in the role matrix.
- Secrets for documents, mobile money and the credit bureau come with their pieces.
- "Last backup" stays empty until `deploy/vault/backup.sh` ran once. In live it
  runs every five minutes.

## 1P Servers and recovery

**Everything here was proven only in containers on one computer. There are no
real servers yet.** Setup and what to do when something happens:
`deploy/live/README.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A11.7 a practice switch to the second site finishes within 4 hours and loses at most 5 minutes of data | `tests/end-to-end/live/system_test.sh`: the whole system, from the stop at site 1 to the first answer to staff at site 2. `recovery_test.sh`: the database there and back while payments go on. Both take a few minutes at most and lose nothing | A small database and fast lines. With real people, who must come together to open the Vault, it takes longer. Practice before the first real payment |
| 11.8 a server is lost and work goes on | `recovery_test.sh`: the machine of the database in charge is killed while payments come in; the copy takes over in about half a minute and no confirmed payment is missing. `vault_test.sh`: one of three Vaults. `system_test.sh`: a machine with programs | |
| 11.8 site 1 is lost or cut off | `recovery_test.sh`: a person starts site 2; site 1 stops by itself when it sees that, also after a restart, keeps its old data and follows | Payments of the last seconds that had not arrived are missing at site 2. While the line is cut, only people can make sure that site 1 is off |
| 11.12 backups, and back to a chosen minute | `recovery_test.sh`: both storages, a copy beside the running database, and the whole system; the key of a database cannot destroy an older backup | The first backup of a new server failed now and then, because making the place for the backups and archiving took the same lock and archiving then waited a minute. Each has its own lock now, and the alert "a backup failed" gives the reason of pgBackRest |
| The Vault with five key holders | `vault_test.sh`: three of five open it, nobody stays administrator, an access works only from its machine, site 2 opens the backup | New parts of the key when a person leaves were not tried |
| Encrypted connections | `system_test.sh`: programs, database, Vault, storage, entry. A live program refuses to start without them | |
| Reports read the copy | `backend/report`: a report waits until the copy has the row of its run; `system_test.sh` | |
| Monitoring tells people | `system_test.sh`: a lost copy arrives at a receiver. 23 rules in `deploy/live/monitoring/rules.yml` | The other rules were not set off one by one. Real mail and a pager company are not connected |

Limits:

- Firewall rules were tried in the containers. The VPN, the exact clock, disk
  encryption and the change of the address for the staff are written steps that
  nobody has tried yet.
- `release.sh` does not work across machines. A live release is done by hand, one
  machine at a time.
- The log of refused attempts stays on the server where they happened. After a
  change of the server in charge, the daily check reads only the new one.
- When site 2 works, it has one database without a copy beside it.
- The load test on real servers is in 2L.

## 1Q Setup wizard

| Criterion | Proven by | Limits |
|---|---|---|
| A5.1 the wizard can be stopped and continued, and shows each missing step | `TestSetupWizard` begins with an empty system and the file for Ethiopia, and goes through all 19 steps until 19 are done. Each step names what is missing first. A record that is taken away opens its step again. Browser test `setup.spec.ts` | Exchange rules come with currency exchange; with one currency the step is not needed |

What else is there: the home of the administration with what needs attention,
often used pages and the latest changes, each only for those who may see it.

Limits:

- Tax and pension rates and holidays are missing in a new system on purpose.
  They need somebody who knows the law of the country.
- An installation from before gets the new rights in the role matrix.
- The PIN of clients belongs to stage 3; the step shows the rules for staff.

## 2A Interest, fees and schedules

The calculation is in `core/internal/calculation`. In the office portal are
"Loan calculator" (Back office, Loans) and "Calculation" (Administration,
Products), tried in a real browser at computer and phone size
(`frontend/apps/office-portal/tests/calculator.spec.ts`). No account uses the
savings part yet, and no loan is kept yet.

| Criterion | Proven by | Limits |
|---|---|---|
| A17.1 each rule has at least three known results from outside the system, equal to the last cent | `savings_test.go` with `testdata/known_savings.json`: 90 accounts day by day, deposits, missed parts and dividends, worked out by another program with exact fractions | No accountant has checked them yet |
| A17.2 interest of each day adds up to the interest posted; tax is a line of its own | the same test takes every account one day after the other as well | |
| A17.3 the amount for early closing is known before the client says yes | `Deposit.Close` and `Deposit.Take` | The page comes with the accounts (2C) |
| A17.4 every channel shows the same money that can be used | One function, `Money.Usable` | The channels come later and must use it |
| A14.1 each rule has at least three known results from outside the system, equal to the last cent | `loan_test.go` with `testdata/known_loans.json`: 100 schedules, 143 loan lives and 6 true costs; `rules_test.go`: published examples and results by hand | No accountant has checked them yet. Waiting interest with equal installments: see decision 18 |
| A14.2 40,000.00 at 18% for 12 months gives 3,667.20 and at last 3,667.18 | `calculation_test.go` | |
| A14.3 due dates move for holidays, and interest follows the chosen days | `rules_test.go`: `TestDueDates`, `TestInterestOfAMovedDate` | The holidays come from the organisation when the loans do (2E) |
| A14.4 a part, early or extra payment shows its effect before the client says yes | `State.Outlook`, before and after; `TestOutlook` | The page comes with the loans |
| A14.5 a penalty never passes its highest total and is not added for our own delay | `TestPenaltyStops` | |
| A14.6 a payment with an earlier date gives the same balance | `TestPaymentWithAnEarlierDate` | |
| A14.7 the true cost contains every fee that must be paid | `Terms.Offer`; `TestOffer` and 11 examples of the European Commission | Shown before signing when the applications come (2D) |
| A14.8 calculator, application and schedule give the same result | `core/internal/app/calculator_test.go`: test of a product, calculator and contract of a loan, also with days off. All call `products.LoanContract` | The application (2D) and the loan (2E) must call it too |
| A14.9 a new rule cannot start before its tests pass and a second person agrees | `core/internal/app/calculation_test.go`: a rule with one wrong cent is refused, a new version waits for its day, a kept contract stays; the second person is the same as for every setting | |
| 14.29 the calculator | `TestCompareLoans`: five ways, checked with the figures of the approved screens | For staff. Clients get it with their apps in stage 3. "Start application" comes with 2D |

Limits:

- "Run all tests" on the page of the rules asks for each rule and keeps nothing.
- The calculator compares ways to pay back only without a product, because a
  product has one way.
- A calculation rule has no choice for rent or a share of the profit (5x), nor for
  the day of a group meeting; the group gives that day when it takes a loan (2E).
- Terms that change with the loan cycle of a client are not in the calculator,
  because it knows no client.
- Periods end with the months of the Gregorian calendar, or count from the first
  day of the account. Months of the Ethiopian calendar are not possible.
- With an average or a lowest balance, the rate at the end of a period counts
  for the whole period.

## 2B Clients and identity, the first part

The record of a client, papers, watch lists, levels, risk and search, in the
backend. The pages came with the third part.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.1 search by name, phone or ID number shows only what the user may see, within 2 seconds | `TestFindClients`, `TestManyClients` | Account numbers are found too. **Missing:** a receipt number is not found in the search on top. With one million clients on the test computer the slowest answer took 0.12 seconds. Real servers: 2L |
| A1.2 nothing is sent while a needed field or paper is missing; a begun registration can be continued | `TestBecomeAClient`, `TestFilesAndSavedForms` | |
| A1.3 each step follows its approval rule; a client with a loan or a balance cannot be closed | `TestChangeAClient` | Accounts and loans add their reasons with 2C and 2E |
| A1.18 (part) a client who may be there already is shown before saving | `TestBecomeAClient`, `TestJoinTwoRecords` | Two records can be joined; accounts move with them from 2C on |
| A15.1 levels, and a company needs its real owners | `TestLevelsAndRisk` | The limits of each level count from 2D on |
| A15.2 nobody is active before the check with the watch lists, and all are checked again within a day after a change | `TestWatchLists`, `TestManyClients`: one million took 40 seconds, so ten million take about 7 minutes | Lists are read from a file. The names on them come from the compliance office |
| A15.3 the level of risk has a reason and a next date | `TestLevelsAndRisk` | |
| Photos and papers survive a lost storage | `TestPapersLieAtTwoPlaces`; the live setup in `system_test.sh` | Those of the last minutes of a lost site can be missing |

Limits:

- The amounts of the levels, the points of the risk and all lists of words in
  `deploy/start/ethiopia.json` are samples.
- A paper number with fewer than four letters or digits is not found by the search.
- Copies made before must be made again with `new-copy.sh`, because the storage
  of photos and papers is new.

## 2B Clients and identity, the second part

Groups, centers, their meetings, and the import of clients from an old system, in
the backend. The pages came with the third part. Decisions: `docs/decisions/0020-groups-and-old-clients.md`.
How to prepare the files: `docs/guides/old-clients.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.4 members can join, leave and move | `TestGroups`, `TestCenters` | The loan module says who cannot leave because of a group loan (2E); the test uses a stand-in |
| A1.4 attendance is kept for every meeting | `TestMeetings`, `core/internal/groups/schedule_test.go` | Savings and installments paid at a meeting come with 2C, 2E and 2F |
| A5.10 a file with persons, companies, groups or members shows each wrong row with the reason, and the good ones come in | `TestImportOfClients`, `TestImportOfCompaniesAndGroups`, `TestOneBadRowOfMany` | Family and extra fields are added on the page of a client. Photos and papers are not imported |
| Ten million old clients fit into a weekend | `TestManyOldClients`: 100,000 clients in 153 seconds, with one file at a time on the test computer | Measured with few clients in the database. Real servers: 2L |
| The level of the old system ends by itself | `TestImportOfClients` | |

Limits:

- Who looks after a client counts from the day of the import, not from the day
  in the old system. When the client joined, and when a member came to the group,
  are taken from the file.
- Two people in one file with the same phone, day of birth and a name that sounds
  alike are found when the file is loaded, not when it is tried. The second one
  stays outside with the reason.
- Moving a group with more than 1,000 members and groups in one step is refused.

Then came what else belongs to a client, also in the backend only. Decisions:
`docs/decisions/0021-collateral-surveys-reports.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.3 collateral and surveys follow their approval rule | `TestCollateral`, `TestSurveys` | Which loans a thing covers, and its release: 2E |
| Reports show a branch only its own clients | `TestReportsOnClients`, `TestManyClients` | Six reports to begin with; the others come with 2J |

- Charges on clients come with 2C, because they need an account to be paid from.
  Online access for clients comes with their apps (stage 3).
- What a client can give as security is not in the reports yet, because its value
  is worked out in the program (2E).

## 2B Clients and identity, the third part

The pages, in the office portal: Back office (Clients, Groups, Centers) and
Compliance (Watch list, Rules), the import of clients under Administration, one
more step in the setup wizard, and clients in the search on top of both portals.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.1 a client is found by name, number, phone or paper | `clients.spec.ts`: the list, and the search on top | |
| A1.2 the form says what is missing, can be kept for another day, and comes back filled in when it is sent back | `clients.spec.ts` | A kept form belongs to one person and ends after 30 days |
| A1.3 a second person says yes to every change | all four files below | |
| A1.4 members come, go and move; who came to a meeting is written down | `groups.spec.ts` | |
| A1.18 (part) the same person is shown before there is a second record | `clients.spec.ts` | |
| A15.1, A15.3 the compliance office changes the rules for levels; a risk can be set by hand | `watch-list.spec.ts`, `clients.spec.ts` | The page of the risk points is checked only for reading; its rule is tested in the backend |
| A15.2 a client with a name like one on a list waits, and the branch does not hear why | `watch-list.spec.ts` | |
| A5.10 old persons, companies, groups and members come from a file | `imports.spec.ts` | |

All tests run on a computer and a phone, and each page is checked for screen readers.

Limits:

- The pages are in the office portal. The counter pages of the branch portal find
  clients with the search on top; a teller serves them there with 2F.
- An active client who turns out to be on a list gets a high risk at once. Holding
  the money back comes with 2D and 2K.
- Many clients of one officer go to another one at once under Branch manager, Portfolio, Move clients (2G).

## 2C Savings, deposits and shares

Savings accounts: opening, payments that are not cash, transfers,
blocks, charges, overdraft, signing rules, interest with tax each night. Deposits with
a term, notices, payments that wait for signatures, standing instructions. Shares and dividends.
Accounts of an old system come from files. Six ready reports and nine views for own ones.
The office portal has the pages: savings, fixed and recurring deposits, shares with dividends,
transfers, standing instructions, the accounts of a client or a group, and accounts in the
search on top. Decisions: `docs/decisions/0024-accounts.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.11 an account opens only when the rules are met; interest, holds, tax, renewal and dividends are the known results | `TestSavingsFromTheFirstDayToTheLast`, `TestLatePaymentsBringTheSameInterest`, `TestDepositsWithATerm`, `TestSharesAndDividends` | No accountant has checked the results yet |
| A1.13 a standing instruction runs on its date once; with too little money it tries again as set and tells the client | `TestStandingInstructions` | Messages go through the test sender |
| A13.3 a payment waits until the signing rule is complete | `TestAccountsOfSeveralPeople`, `TestSignaturesAndNotices` | A payment can wait for the other signatures. Staff write down who signed; the picture of a signature is not compared by the system |
| A13.5 the guardian acts until the set age, then the account asks for papers | `TestAccountsOfSeveralPeople` | |
| A13.6 end date, missed deposits and notice days work as the product says | `TestDepositsWithATerm`, `TestDepositsThatEndEarly`, `TestDepositsAndDaysOff`, `TestRecurringDeposits`, `TestSignaturesAndNotices` | Only the whole deposit can be taken early |
| A13.9 each account has a number and a ledger account | `TestSavingsFromTheFirstDayToTheLast`; loans: `TestPayingALoanOut` | |
| A13.10 an account moves only as in the status rules; a blocked one accepts no debit | `TestWhatStopsAnAccount` | |
| A5.10 (part) old accounts come in with a balance check | `TestImportOfSavings`, `TestImportOfDeposits`, `TestImportOfDepositsByParts`, `TestImportOfShares`; the report "Client money and the ledger" in `TestReportsOnAccounts` | Tried with sample files. Loans come with 2E |

`TestWhoWorksOnAccounts` tries the rights: an officer opens, a teller pays, a
supervisor checks, the compliance office writes down orders of courts, and nobody
sees the accounts of another branch. It also shows that one broken account does not
stop the night.

Limits:

- The pages were tried in a real browser at computer and phone size (`accounts.spec.ts`): opening,
  payments, signatures, blocks, deposits with a term, shares, a dividend until it is declared, corrections of a request
  that was sent back, and the automatic accessibility check. Paying a dividend, waking up a dormant
  account and giving back unclaimed money are proven in the backend only.
- The back office takes no cash. Cash moves only at the counter, with an open drawer.
- Old accounts: about 700 a second on the test machine (6,000 savings accounts), so 10 million
  need several nights or a faster way before a really large move. An old deposit whose term is over
  is refused; the old system must pay it out first. When an old deposit ends early, interest
  that the old system had already added to its balance is not taken back.
- The report "Savings movement" (start, in, out, end by product) needs sums of each day; it comes with the rest of 2J.
- Standing instructions pay to accounts of this institution. Other banks come with
  the partners (stage 3).
- Money that a loan holds: see A13.2 in 2E. The account page and the counter say how much can be
  taken out. The lists of accounts still show the whole balance for a compulsory account.
- The highest balance of a client level counts for each account by itself.
- The seventeen account types of the start file are samples. The compliance office
  must confirm them, the basic account most of all.
- The night was measured with 2 million savings accounts, see 2L. Not yet with 10 million.

## 2D Limits and client blocks

Limits by office, for one payment, one client and the whole branch; the amounts of
the National Bank; special limits with a permit; exceptions for one payment; blocks
for the clients of branches and districts. The pages are in the office portal under
Administration, Organization ("Office limits" and "Client blocks"), on the page of
each client, and next to the amount of a withdrawal or transfer. A branch manager has
"Limits and blocks" in the branch portal. Decisions: `docs/decisions/0026-limits.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A22.2, A22.3, A22.5, A22.6 a limit counts for its branch only, all branches count together for a client, the lowest limit wins and is named, a branch is never above its district | `TestLimitsOfOffices` | At the counter and in apps as soon as they exist |
| A22.4 two withdrawals at once cannot pass the limit | `TestTwoWithdrawalsAtOnce` | |
| A22.7 an exception works once, after a yes of a higher office | `TestPermitsAndExceptions` | |
| A22.8, A22.12, A22.15 a block follows the clients of the district to every branch, an urgent one ends after 4 hours, blocks of the compliance office stay | `TestClientBlocks` | |
| A22.9, A22.10 (part) what each level stops; incoming money always arrives | `TestClientBlocks`, `TestInstructionsAndLimits` | Loan payments in cash: `TestLoanPaymentsInCash`; salaries of companies with stage 4 |
| A22.11 a reason and an end or a review date; not the own request; the standing limit counts again afterwards | `TestLimitsOfOffices`, `TestClientBlocks` | |
| A22.13 (part) the client sees the message with the help number, never the reason | `TestClientBlocks` | In the languages in which somebody wrote the text; there is no check yet that none is missing |
| A22.14 who asked, who approved, what was stopped | `TestLimitsOfOffices`, `TestClientBlocks` | |
| A22.16 without an answer nothing is paid | Every payment asks in its own transaction | Tried for each channel when it is built |
| A22.17 to A22.21 the National Bank limit, its weekly report, and the special limit with its permit | `TestLimitsOfOffices`, `TestPermitsAndExceptions` | |

`limits.spec.ts` goes through the pages in a real browser at both sizes, in both portals,
with the second person, a request that is sent back and the automatic accessibility check.

Limits:

- **All amounts are samples.** The compliance office must confirm the limits of the
  National Bank and those of the client levels.
- Channels in use are the staff in a branch and standing instructions. The others can be
  chosen in a limit already, and count from the day they exist.
- The number of clients before a block does not say yet how many loan payments are due (rest of 2E).
- A limit for the whole branch makes the payments of this branch wait for each other. How
  many a large branch can make was not measured (2L).
- The weekly report for the National Bank is ready, but somebody must plan it under
  "Reports by time".
- Clients hear when a block starts, not when it ends early.
- An installation that exists already must give its roles the new rights for limits, special
  limits, exceptions and blocks.

## 2F Branch portal, the frame

The first part of 2F. It meets no acceptance criterion alone. What was tried, in a
real browser at computer and phone size (`frontend/apps/branch-portal/tests`):

- one sign in opens both portals, and the switch on top of the menu leads from
  one to the other;
- the menus of teller, supervisor and branch manager as in the approved design.
  Pages that are not built say what brings them. In live they are hidden;
- a request that was made in the office portal is checked in the branch portal,
  sent back, and corrected on the page where it was made;
- lists are cards on a phone; the automatic accessibility check (WCAG 2.2 AA)
  finds nothing on ten pages;
- in containers behind the entry, with a new release while pages are opened
  (`tests/end-to-end/release_test.sh`), and on the live setup of two sites.

Limits:

- **My drawer** shows the cash, what went in and out, and the own requests. The
  search of a client comes with the rest of 2F.
- **Overview** of a branch manager shows what waits and the reports of a first
  page. Loans, collections and cash come with 2G, and so does the view of a
  district.
- Everybody sees "My drawer", also without a right for the counter: it holds the
  own requests.
- `/` still leads to the office portal.
- Copies made before must be made again with `new-copy.sh`. A live plan needs
  the line `branch_portal` under `[release]`.

## 2F Cash and drawers

Vaults, drawers and counts, with ten pages in the branch portal. Decisions:
`docs/decisions/0023-cash.md`. A whole day of a teller, with a request that is sent
back and corrected, is tried in a real browser at computer and phone size
(`frontend/apps/branch-portal/tests/cash.spec.ts`).

| Criterion | Proven by | Limits |
|---|---|---|
| A3.8 cash is counted by note, coin and currency; every movement needs both people; the limit of a drawer warns | `TestCashDay`, `TestCashRules` | |
| A3.10 a drawer with a difference closes only with a reason and an approval; one open drawer for one cashier | `TestCashDay`, `TestCashRules` | |
| A3.1 a payment needs an open drawer with enough cash, and never uses the same money twice | `TestCashRules`: eight payments at the same moment | |
| A3.15 start, in and out give the counted cash, or the difference shows | `TestCashDay` | |
| No day ends with an open drawer | `TestDayEndWaitsForDrawers` | |

Limits:

- Not there: working hours of cashiers, changing notes for the same value, cash
  sent from one branch to another, and the most cash in a vault.
- The check of a count shows notes and coins as a list of changes, not as the
  sheet on which they were counted.
- A closed day of an office is not opened again on the same day.
- An installation that exists already needs two things from its administrator:
  the rights "Cash and drawers" for its roles, and the ledger accounts for the
  activities cash shortage and cash surplus.
- Cash of the ledger that was booked by hand after a vault has started shows as a
  difference on its page. It is not corrected by itself.

## 2F The counter

Deposits, withdrawals, transfers, new savings accounts, cheques and payments that are
taken back, with a receipt for each. The pages are in the branch portal under Counter
and Transactions, for supervisors under "Small withdrawals" and "Payments". The amounts are
in the office portal under Administration, Maker and checker, "At the counter".
Decisions: `docs/decisions/0029-counter.md` and `0030-remittances.md`. `cash.spec.ts` and `approvals.spec.ts` go through the
pages in a real browser at both sizes.

| Criterion | Proven by | Limits |
|---|---|---|
| A3.1 drawer, account and ledger change together; a receipt number is never used twice | `TestCashAtTheCounter` | |
| A3.2 a withdrawal above the free money or a limit is refused; above the set amount it waits | `TestCashAtTheCounter`, `TestSmallWithdrawals` | |
| A3.3 a new account follows the rules of the back office; a transfer shows the name of the receiver first | `TestCashAtTheCounter`, `cash.spec.ts` | |
| A3.7 a returned cheque takes the amount back and adds the charge | `TestCheques` | |
| A3.9, A3.15 a payment is taken back with a reason and an approval, and names the first receipt; both show in the cash book | `TestCashAtTheCounter` | Only today, at the same office |
| A3.16, A25.5, A25.11 the amount without a second person, for one client, one day and each office; the daily list and who read it | `TestSmallWithdrawals` | |
| A1.14 money sent by name is paid once, to the person with the reference and an ID paper that fits; a name like one on a watch list waits for head office | `TestRemittances`, `TestRemittancesBack`, `TestRemittancesHeld`, `cash.spec.ts` | One institution only |
| A1.18 (part) a client is served at another branch only within the set amount | `TestClientsOfOtherBranches` | |

Limits:

- **The two amounts are samples:** 10,000 a day without a second person, 25,000 a day for
  clients of other branches.
- Not there yet: closing an account with its last cash. Receipts by SMS: see
  "2H Messages about payments".
- **Money sent by name has sample amounts too:** 20,000 for one, 50,000 a day for one client,
  a fee of 10 and 0.5%, 30 days to fetch it. It is in the own currency and in cash only.
  The sender must have an account. A payout to the wrong person cannot be taken back in the
  program. Partners outside come in stage 3.
- Bills, exchange and salaries in cash say on their pages that they come later.
- A payment that was made yesterday is corrected in the back office, not at the counter.
- An institution that exists already must give its roles the rights "Clients at the counter"
  and set the two amounts. Until then every withdrawal waits for a second person.

## 2H Complaints of clients, the first part

Complaints with number, owner, last day, answer and money back. The pages are in the
office portal under Back office, Clients, Complaints. Decisions:
`docs/decisions/0033-complaints.md`. `complaints.spec.ts` goes through the pages in a real
browser at both sizes.

| Criterion | Proven by | Limits |
|---|---|---|
| A16.3 a complaint gets a number, an owner and a last day, and the client hears the answer | `TestComplaints`, `complaints.spec.ts` | SMS go to the test provider only. Clients cannot write one themselves before their app is there |

Limits:

- Only registered clients can complain. Somebody without an account cannot be written down.
- When the client wants the answer by phone or letter, a member of staff tells it. The page says so,
  but does not check that it happened.
- Asking the receiver of a wrong payment to give it back comes with the payments in the client app.
- The page shows the days of the month and the late ones. The report by kind comes with the other reports.
- Money that goes back is booked as goodwill (53300) with the chart that comes along. An
  institution that exists already must choose the cost account under Accounting, Activity
  mappings, "Money given back after a complaint".
- An institution that exists already must give its roles the rights for "Complaints of clients".

## 2H Late loans

The next step by days late, contacts, promises, letters, decisions, court, and the sale of a security. The
pages are in the office portal under Back office, Loans, Late loans. Decisions:
`docs/decisions/0035-late-loans.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A16.4 the next step appears by days late | `TestLateLoans`, `TestStepsForLateLoans`, `late-loans.spec.ts` | |
| A16.4 money left after a sale goes back to the client | `TestSellingASecurity`, `late-loans.spec.ts` | It goes to a savings account of the owner in the currency of the loan. Without one, somebody must open it first |

Limits:

- Days, hours, two broken promises and the words of the letters are samples. A lawyer must read the letters
  before a real client gets one.
- Reminders and letters by SMS go to the test provider only. A letter on paper is printed from the history
  and signed by hand.
- A visit has no place on a map and no photo of the house. That comes with the app for loan officers.
- The night with a million loans was not measured, also not in 2L.
- An institution that exists already must give its roles the rights for "Late loans".

## 2H Collection sheets

Write down what a group, a center or the clients of a loan officer gave, print an empty sheet for the
meeting, and count the cash at the counter. The pages are in the office portal under Back office, Loans,
Collection sheets, and in the branch portal under Teller, Collection sheets. The last payment of a
loan in cash is rounded up to the next coin. Decisions: `docs/decisions/0038-collection-sheets.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.12 the sheet has everybody with what is due, and nothing is booked before the cash is counted | `TestCollectionSheets`, `cash.spec.ts` | |

Limits:

- The sheet of an officer has only clients with something due. Others pay at the counter.
- Payments count from the day the teller counted the cash, not from the day of the meeting.
- One currency for each sheet. A center with more than 300 clients needs a sheet for each group.
- Writing a sheet without a connection comes with the app for loan officers.
- An institution that exists already must give its roles the rights for "Collection sheets", and must choose
  an account under Accounting, Activity mappings, "Cents that no coin pays, at the end of a loan".
  Without it a last payment with such cents is refused with that message.

## 2H Death of a client

Write down that a client died, stop the loans and the accounts from that day, keep the answer of the
insurer, pay loans with the savings, give the rest to the family and close the client. The pages are in the
office portal under Back office, Clients, Deaths. Decisions: `docs/decisions/0039-death-of-a-client.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A16.6 charges stop from the date of death | `TestDeathOfAClient`, `deaths.spec.ts` | |
| A16.6 a mistake leaves nothing behind | `TestTheClientLives`, `deaths.spec.ts` | Standing orders are written again by hand |

Limits:

- Nobody writes to the insurer. The system only keeps the question and the answer.
- What the insurer pays is booked on the account "Money that came to the bank" of the loan product. Matching it with
  the statement of the bank is done under Accounting.
- A loan with a part that is not paid out yet must drop that part first.
- Loans that were written off are not in the case. The rest of such a debt stays where it was.
- Shares are sold back on the page of the share account before the client is closed.
- What cash the family gives for a loan is taken at the counter as any payment.
- An institution that exists already must give its roles the rights for "Death of a client".

## 2H Social results

Four ready reports about clients: Social results by year, Social results by office, Poverty level by year and
Change of the poverty score. The address of a client has a new field, Town or countryside, also in the file
for old clients. Decisions: `docs/decisions/0040-social-results.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A16.7 social results by year and branch | `TestSocialResults` | Past years show the office where the client is today |
| A16.7 pages about clients work with a screen reader and very large letters | `portal.spec.ts` of both portals, `readable` in every browser test | Voice and pictures for people who do not read belong to the app for clients (stage 3) |

Limits:

- The questions of a poverty survey are the choice of the institution. None is loaded at the start.
- "Not known" stays high until somebody asked the clients who are there already.
- First loans of a year and clients with a disability, which the design shows, are not counted.
- An institution that exists already must add the four reports by hand from `deploy/start/ethiopia.json`.

## 2H Messages about payments

After each payment on an account the client gets an SMS with the amount, the last digits of the account,
the balance and the number of the receipt. Loans paid in cash, loans that are paid out or paid back, and money
sent by name have their own messages. Days and amounts look the same in all messages and letters:
27 Jan 2027, ETB 1,500.00. An administrator can change each text and switch each of these messages off.
Design: [0041](decisions/0041-messages-about-payments.md).

| Criterion | Proof | Limit |
|---|---|---|
| A3.1 the client gets a receipt with the number, now also on the phone | `TestReceiptsByMessage`, `TestReceiptsOfLoans` | Only to the test provider, because there is no SMS company yet |
| 1.18 sender and receiver of money sent by name hear of it | `TestMessagesAboutMoneyByName` | In the language of the sender |
| A message can be switched off | `TestReceiptsByMessage`, `messages.spec.ts` | Only messages about payments |

Limits:

- **Each SMS costs money.** All these messages are on at the start. An institution that does not want to
  pay for them switches them off under Message texts.
- For a joint account only the first owner gets the message.
- Interest, monthly charges and tax come without a message.
- The texts are in English until somebody writes them in other languages. The name of the month stays English.

## 2H Accounts that nobody uses, and unclaimed money

Warnings before an account sleeps and before its money is moved, waking up with an ID, the rule and the payment to
the authority. The page is in the office portal under Back office, Savings, Unclaimed money.
Decisions: `docs/decisions/0034-unclaimed-money.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A16.6 (part) a dormant account opens again only with an ID | `TestWhatStopsAnAccount`, `TestUnclaimedMoney` | "Charges stop from the date of death": see Death of a client |

Limits:

- 15 years and 90 days are samples. Nobody has confirmed that they hold for microfinance institutions.
- The program does not publish the notice. It only asks for its day.
- One payment closes 1,000 accounts at most. More need a second payment.
- The warnings go to the SMS test provider only.
- The payment to the authority was tried in a browser by hand with sample accounts; the browser tests cover the
  rule and the page, the backend tests cover the payment.
- An institution that exists already must give its roles the rights for the rule and the payment.

## 2G Branch manager

The overview, clients and loans to approve, loans to pay out, new terms and losses, the credit
committee with votes and meetings, the portfolio at risk, the loan officers and moving many clients. The pages are in the branch portal under Branch
manager. Decisions: `docs/decisions/0032-branch-manager.md`. `manager.spec.ts` goes through the
pages in a real browser at both sizes.

| Criterion | Proven by | Limits |
|---|---|---|
| A2.1 a district manager sees only the own branches; the figures of late loans are those of the list of the same day, and each group of late days opens its loans | `TestNumbersOfTheBranches`, `TestLoansAtRisk`, `manager.spec.ts` | |
| A2.2 values before and after; many requests at once only within the own limit | `TestMakerAndChecker`, `TestRulesForCheckers`, `approvals.spec.ts` | |
| A2.3 only approved loans with a valid approval are shown; who asked for the approval cannot pay out | `TestPayingALoanOut`, `manager.spec.ts` | |
| A2.4 the new plan stands beside the old one before the decision, with what it costs the client | `TestNewTermsOfALoan`, `manager.spec.ts` | |
| A2.5 every vote is kept with name, time and reason; nobody votes about an own client | `TestWhatALoanNeeds`, `TestCommitteeSaysNo`, `manager.spec.ts` | |
| A2.7 the new officer has the moved clients at once, the history keeps the old one | `TestClientsOfAnOfficer`, `manager.spec.ts` | |
| A2.8 the cash of a branch is that of its cash accounts | `TestNumbersOfTheBranches` | |

Limits:

- How much of what was due each loan officer collected in a month is not shown yet.
- The months of the portfolio at risk begin with the first day end after this version.
- The overview counts loans in the currency of the institution only. The portfolio at risk
  can show each currency.
- Loans, applications and clients open in the office portal.
- One request moves at most 300 lines, with the members of the groups 1,000 clients.
- The overview shows 200 branches at most, those where something waits first. Its sums hold all.
- An institution that exists already must give its roles the rights to move
  clients between officers and for "Meetings of the credit committee".

## 2E Loan applications, the first half

From the first talk to the yes of the client, for a person, a company or a group.
The pages are in the office portal under Back office, Loan applications: the list
with the stages, a form in five steps that checks before it sends, one page for
each application, the facts sheet to print and sign, the lending limits and the
connected clients. `loan-applications.spec.ts` goes through them at both sizes, also
with a request that is sent back.
The decisions are in `docs/decisions/0022-loan-applications.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.5 the preview is the schedule of the loan | `TestLoanForOnePerson` | The account of the loan has the same payments, see the next section |
| A1.9 one application of a group is one loan for each member, with the same totals | `TestLoanForAGroup`, `TestALoanOfAGroupIsPaidOut` | |
| A1.10 one stage at a time, with days and owner | `TestLoanForOnePerson` | |
| A12.7 the checks run again when somebody says yes | `TestWhatALoanNeeds`, `TestLendingLimits` | And once more before paying out, see the next section |
| A15.6 above a lending limit there is no loan; the limits are those of the ledger | `TestLendingLimits` | |
| A5.11 a product that asks the credit bureau needs the yes of the client with its day; the day of the question and the answer stay with the application | `TestTheYesForTheCreditBureau` | **Missing:** a connection to the bureau. A person asks there and writes the answer down |
| A16.1 the client accepts a facts sheet with the real cost | `TestLoanForOnePerson` | |
| A16.2 the share of debt, refused or decided higher up | `TestLoanForOnePerson`, `TestLendingLimits` | |
| A16.5 a security never counts for more than its value | `TestWhatALoanNeeds` | |

Limits:

- **The lending limits, the share of debt, the days to accept and to give the money
  back are samples.** The compliance office must confirm them before real money.
- The score is only a reminder for a person. There is no connection to it yet.
- Loans in another currency than that of the joint reports cannot be approved while
  a lending limit is set, because there are no exchange rates before 5A.
- "Only for women" compares the gender of the client with the word "Female" of the
  list; a list in another language needs the same word.
- An institution that exists already has no role "Credit committee", and its
  officers no rights for loans. Somebody gives them in the role matrix.
- The facts sheet has words only in English. For another language somebody writes
  them under "Words of the loan facts sheet".

## 2E Loan accounts

A loan that the client accepted is paid out into a savings account, at once or in
parts, paid back from savings accounts, changed, replaced by another loan, sold or
written off. The pages are in the office portal under Back office, Loans: the
list, and one page for each loan with its balance, late days, next payment,
payments, movements, parts, terms and security. `loans.spec.ts`,
`loan-payments.spec.ts` and `loan-changes.spec.ts` go through them at both sizes,
also with a request that is sent back.
A teller takes loan payments in cash in the branch portal (Counter, Loan payment),
also for loans of other branches: `TestLoanPaymentsInCash`, `cash.spec.ts`.
The decisions are in `docs/decisions/0031-loan-accounts.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.5 the loan has the payments of the preview | `TestPayingALoanOut` | |
| A1.6 balance, late days and next payment are those of the ledger | `TestPayingALoanOut`, `TestFeesTaxesAndPenaltiesOfALoan` | |
| A1.7 a payment is split in the order of the product; taking it back gives exactly the earlier balance and keeps both entries | `TestPayingALoan` | |
| A1.8 who asks for a change cannot approve it; the client gets a message | `TestNewTermsOfALoan` | No message when a loan only stops counting income |
| A1.9 each member of a group has an own loan | `TestALoanOfAGroupIsPaidOut` | |
| A12.1 each kind of loan is asked for, approved, paid out, paid and closed: micro, business, farm, personal, salary, school, house, vehicle, with a security, staff | `TestTheLifeOfEachKindOfLoan` | A product for groups or for staff is refused for others |
| A12.2 the member who does not pay is seen in the group; the next step of a loan is open only after the one before was paid back well | `TestAMemberWhoDoesNotPay`, `TestALoanInSteps` | The product must say "Count in the loan cycle of the client" |
| A12.4 a loan from pay shows the employer | `TestTheLifeOfEachKindOfLoan` | **Missing:** the employer does not send the money by itself. Company services come in a later stage; until then the loan is paid from the savings account |
| A13.2 savings that a loan holds cannot be taken out, sent or paid by a standing instruction; the answer says how much and for which loan; they are free when the loan ends | `TestSavingsThatALoanHolds`, `TestCompulsorySavings`, `TestTheCounterKeepsHeldSavings`, `TestHeldSavingsPayALostLoan` | See the limits below |
| A12.3 a loan in parts: the next part needs a person who checked the stage | `TestALoanInParts` | |
| A5.10, A11.8 for loans: each wrong row is shown, good ones load alone; number and balances are those of the old system | `TestImportOfLoans`; `TestLoanThatCameInTheMiddle`: it goes on as it would have gone on there | With a real file of the institution only in 2L |
| A12.12 a loan that replaces another keeps the link and the late days | `TestOneLoanPaysOthersBack` | |
| A12.7 the checks run once more before the money goes out | `TestPayingALoanOut` | |
| A16.1 no money before the facts are accepted; giving back in the first days costs nothing | `TestPayingALoanOut`, `TestGivingALoanBack` | |

The day end works out about 2,000 loans in a second on the small test machine, for
one office at a time; offices run beside each other. Measured with 5,000 loans in
their second month.

Limits:

- A charge that a person adds by hand gets no tax on top, and its income goes to
  the accounts of the fees of the product. It can be taken back like a payment.
- A loan payment in cash counts from today and is taken back only on the same day
  and at the counter, as with savings. A cheque goes into savings first.
- The ready reports of loans show how a loan stood at the last day end. An
  institution that exists already does not get them by itself.
- Old loans come in with a file (Bulk import, Loans), each in the middle of its
  life. Not taken over: guarantors and securities, payments that were made there,
  the rest that a product asks with the last payment, and loans that were written
  off there. Penalties paid there do not count for the highest sum of penalties.
- Loans are paid out only into a savings account of the client.
- A payment can count from a day up to 31 days back, but not from before the
  payout or the last change of the loan.
- When a floating rate changes after the payout, somebody must give the loan its
  new rate by hand.
- Late interest that goes into a new plan counts as income.
- The facts sheet says "This loan pays back" in English only.
- A client who still owes money from a loan that was written off can be closed.
- How much is held is set for each loan product with "Savings held %". A product
  that exists already holds nothing until somebody sets it.
- **Missing:** savings of guarantors are not held, only their promise is counted. The
  facts sheet does not name the held savings. Loans that came from an old system
  hold no part of the savings.
- The person who asked for the yes to a loan cannot also ask for its payout.
- An institution that exists already gives the new rights "See loans", "Pay a loan
  out", "Take a loan back in the first days" and those of payments, changes and
  losses to its roles in the role matrix.

## 2I Closing and statements, the first half

The decisions are in `docs/decisions/0027-closing-and-statements.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A4.7 no entry can be dated in a closed period; opening it again needs two people | `TestClosing`, also for another module; `TestClosingWhileBooking`: entries come in while the period closes | |
| A4.8 the trial balance is equal; all offices together leave out money between branches | `TestStatements` | One currency at a time. The group currency comes with 5A |
| A4.9 every line that does not match has an age, an owner and a last date | `TestSuspense`; lines of statements: `TestMatching`, `TestMatchingAtNight` | |
| A4.10 money between branches is zero in total at every day end | `TestOpeningBetweenOffices`: the day end stops when it is not | Opening balances may differ until the last office is in |
| A4.12 the year end moves the exact profit to retained earnings, and the old year is locked | `TestYearEnd` | |
| A4.14 the ledger equals the trial balance of the same day; the results of all branches equal the income statement | `TestStatements` | Fees, interest not yet paid, tax and budget come with accounts and loans |
| A4.15 a comparison shows both times; an open month names the offices; one branch, one district or all | `TestStatements`, `TestClosing` | |

Limits:

- The pages are in the office portal under Accounting: Closures (with the year
  end), Suspense (with money between branches), Trial balance, Balance sheet (with
  the cash flow) and Income statement (with the result by branch). Files and
  printing of a statement still come from the report with the same name, without
  the comparison. Tests in a browser: `apps/office-portal/tests/closing.spec.ts`.
- Speed, on the small test machine with 800 branches, 30 accounts and 169 days: a
  statement over all branches takes 0.4 to 0.7 seconds, one of a district 0.02.
- **Provisions (4.9)** and **possible debts (4.15)** have their own sections below.
- The cash flow statement goes by a setting of each ledger account: cash, daily
  work, investing or financing. The institution's accountant must confirm it.
- Unmatched money moves to ledger accounts only. Moving it to the account of a
  client comes with 2D.
- An institution that exists already chooses the accounts for the activities
  "Money that is not matched yet" and "Result of the years that ended" itself.
  Its three ready reports about income still count the entry of the year end.
- **Matching of statements (4.12)**, decisions in `docs/decisions/0028-matching.md`,
  page Accounting, Partner matching. A statement comes as an Excel or CSV file
  with the headings of our template. The own forms of the banks, and statements
  that arrive without a person, come with the partners in stage 3. Matching
  100,000 lines with 100,000 entries takes 14 seconds on the small test machine;
  loading a file of that size was not measured. Tests in a browser:
  `apps/office-portal/tests/matching.spec.ts`.

## 2I Provisions for loans

Decisions and the source of the sample percentages:
`docs/decisions/0036-provisions.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A4.6 the provisions of all loans are exactly the account in the ledger at a month end; taken back on the first day of the next month when the rule says so | `TestProvisions` | |
| 4.9 both ways, by days late and in three stages; one is booked, the other only shown | `TestProvisions`, `TestProvisionsWithOtherRules` | The figures of the own way are not checked by an accountant yet |
| 14.27 a loan that was written off leaves the provision | `TestProvisions` | At the next month end |
| The year cannot end before its provisions are booked | `TestProvisions`, `TestYearEnd` | |

Limits:

- The pages are in the office portal under Accounting, Period end, Provisions. The
  drawn screen "Expected credit loss" is a part of the same page. Tests in a
  browser: `apps/office-portal/tests/provisions.spec.ts`; booking after the yes of
  the second person is proven by `TestProvisions`, not in the browser.
- **All percentages, chances and losses are samples.** Compliance and the
  accountant must confirm them before real money moves.
- A booked month cannot be undone. The next month corrects it.
- An institution that exists already gives the new rights to its roles, adds the
  criteria for the expected loss, and turns the job "Provisions" on itself. Own
  criteria that were made before this need the new fields.
- The facts of all month ends stay in one table that is not divided by time yet.
- Changing active criteria was impossible before, because the test compared them
  with themselves. That is repaired.

## 2I Possible debts

Decisions: the second half of `docs/decisions/0036-provisions.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A4.11 guarantees and unused credit lines stand under the balance sheet and count in the lending limits of one client; parts of a loan that are not paid out yet count too | `TestPossibleDebts`, `TestALoanInParts`, `apps/office-portal/tests/possible-debts.spec.ts` | Only in the currency of the institution, until there are exchange rates |

Limits:

- A possible debt is written down by hand. Nobody can draw on a credit line in the
  system, and nothing is booked when one is used: the payment or the loan is booked
  where it happens. Papers cannot be attached yet.
- They do not count in the limits for staff and for sectors, and the security is
  not taken off.
- Numbers can have gaps, because a request that is refused uses one.
- Nobody gets a message when a last day passes. The list "Last day passed" shows it.

## 2J Reports by time and kept reports, the first half

A report goes to people or roles each day, week or month and is kept. Decisions:
`docs/decisions/0025-reports-by-time.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.22 a planned report reaches the chosen people at its time; after three tries the administrators hear it | `TestReportsByTime`: with a day that is still open, and with the report program switched off; `TestTimes`; the pages in `apps/office-portal/tests/reports.spec.ts`, also a request that was sent back and corrected | The message goes to the portal and by e-mail |
| A1.23 no line of another branch, also in a file; every opened or taken report is in the list | `TestReportsByTime`: one sending to a manager and an accountant, and a manager who moves to another branch | |
| Large files need a second person; hidden digits; a number on each file | `TestKeptReports`: 30,000 rows; `TestHide` | At most 200,000 rows and about 24 MB of text |

Limits:

- **Not built:** sending to a partner or a folder, and files by e-mail.
- One worker makes one report after the other. 800 reports of 3 seconds each take
  40 minutes, so sendings to all branches should not all have the same time. The
  real speed was not measured; that is part of 2L.
- Which columns hide their digits is chosen by the author of a report. No report of
  today holds such numbers, except "Payments of loans" and "Unclaimed accounts".
- Kept reports are removed after 400 days. This is not a setting yet.
- An installation that exists already must give its roles the new rights: "Send
  reports by time", "Take a file with more than 20,000 rows" and "See whole numbers".
- A copy without a storage for files cannot keep reports. Sendings fail there.

## 2J Ready reports, the second half

Ten more ready reports: savings movement (by product, and by day), unclaimed
accounts, complaints (by kind, and by office), late loans and the next step,
promises of clients, provisions (by category, and by office), and guarantees and
unused credit lines. Loans by risk range and the sum of dormant money for each
office are in "Loans by late days" and "Dormant and unclaimed money" since before.

| Criterion | Proven by | Limits |
|---|---|---|
| Start, what came, what went and end fit each other, also when a client pays after the day end | `TestReportsOnSavingsMovement` | The day end adds up each day; days before this version are not there |
| A1.17 totals equal the ledger on the same day; a district is the sum of its branches | `TestReports`, `TestReportsOnAccounts`, `TestReportsOnLoans`, `TestReportsOnClients` | |
| A1.21 each report has its own choices; the first and the last day count; days in the wrong order give a message | `TestReports`, `TestReportsOnSavingsMovement` | |
| Each person sees only the own offices | `TestReportsOnSavingsMovement`, `TestReportsOnTheRest`: a branch manager and a second branch | |

Limits:

- "Savings movement" counts to the last day end, not to this moment. When no day
  before the first one is kept, the start is worked out from the first day.
- Money of accounts that moved to another office stands in "Between offices". For
  the whole institution it is zero.
- What is taken back lessens the side on which it stood, so it does not count as
  new money.
- An institution that exists already adds the reports itself, from
  `deploy/start/ethiopia.json`.

## 2K Compliance: cases, ratios and reports for the authority

Rules look at payments, find what is unusual, and the compliance office decides about it. The office portal
has the pages Cases, Limits and ratios, Reports and, under Rules, Payments. Decisions: `docs/decisions/0037-compliance.md`.

| Criterion | Proven by | Limits |
|---|---|---|
| A15.4 a rule is changed in the portal; each alert has an owner, a decision and a reason; other staff do not see the case | `TestRulesThatLookAtPayments`, `TestCasesThatNobodyElseSees`: with a teller, a loan officer, a branch manager, an administrator and an auditor; `compliance.spec.ts` | |
| A15.5 a risky payment waits before money leaves | `TestRiskyPaymentsWait`: cash, a transfer, a woken account and money sent by name | The four rules are off until compliance turns them on. Cards and apps come in stages 3 and 4 |
| A15.6 the ratios equal the ledger, with a warning before the limit | `TestRatios` | The bad loans are not less provisions yet. Only the currency of the institution |
| A15.7 the maker cannot approve; not while a check says no; reminder before the last day and every day after | `TestAuthorityReports` | The three forms are samples made of ready reports |
| A15.8 for all reports | `TestAuthorityReports` | |
| A15.8 the first and the corrected file both stay, with receipt and both names (large cash) | `TestLargeCash` | |

Limits:

- **The amounts are samples** until somebody from compliance confirms them.
- Limits, last days and forms are samples until compliance confirms them.
- A quarter and a year begin with the first day of the business year (8 July), a month with the first of the Gregorian month.
  The last day does not move when it is a day off.
- "Higher risk" and "block" at the end of a case are written down only. They are done on the pages of the client.
- Nothing is sent to an authority. Somebody sends the file and writes down the receipt.
- Large cash counts only in the currency of the institution. Cash that is paid to the receiver of money
  sent by name does not count, because the receiver is no client.
- The legal amount for large cash (300,000 ETB) is a sample from a letter of 2017. The days to answer are the same as
  for alerts.
- The question inside a payment takes well under a millisecond with 2 million clients, see 2L.
- The rules count only in the currency of the institution. Money sent by name does not go through an
  account, so these rules do not see it.
- The rules look at payments since the installation of this version, and at 90 days before it as history.
- The job looked at 28,000 payments a second on the test machine (2L). It was not measured with 100 million payments a month.
- An institution that exists already must give two people the rights under "Unusual payments and
  cases". Until then alerts have no owner.
- Two administrators together can give somebody the rights to see cases. The audit trail shows it.

## 2L Load

**All figures are of one test machine** with 4 cores and 15 GB of memory. The program, the database with
its disk, the Vault and the people who pay were all on it. They say what is slow, not what real servers
can do. SMS receipts, limits, payment rules and the audit trail were on. Measured with 2 million
clients, 2 million savings accounts, 800 branches and 6 million old payments:

| What | Figure |
|---|---|
| Payments between accounts, 16 people at the same time | 525 a second; half within 30 ms, 99 of 100 within 56 ms |
| The same beside the day end | 407 a second; 99 of 100 within 75 ms. Before 2L it was 156 |
| Day end with 2 million accounts, beside those payments | 2 minutes 12 seconds, of which interest 1 minute 43 |
| Job that looks at payments with the rules | 6 million in 3 minutes 31, about 28,000 a second |
| Lists and searches of clients, accounts, entries, requests and the audit trail | 2 to 35 ms, the first time up to 95 ms |
| The numbers above the list of clients | 175 ms, when all 2 million clients joined in this month |
| Closing a month for 800 branches | 0.7 seconds; its trial balance and statements about 25 ms |

**The aim of 1,700 payments a second is not reached on this machine.** One payment asks the database
about 56 times, and all four cores are busy. The next steps would be real servers, with the
database on a machine of its own, and fewer small questions in a payment.

Mended:

- A payment could read the outgoing payments of the whole institution, when the statistics of the database were old.
- Records were looked up by a list of numbers, for which the database planned anew each time.
- Reading what one account of the books holds went through all its lines. It took 0.5 seconds with 6 million
  payments, more every month, and now takes 2 ms (migration 0094).

Repeat it with `BINAS_LOAD`; `backend/core/internal/app/load_test.go` says how. Not measured:

- Real servers, a second copy of the database, and lines between offices.
- 5 or 10 million clients, a million loans, and a year of payments.
- Cash at the counter by many tellers at once. Receipt numbers are counted for each branch, so
  payments of one branch wait for each other for a moment.
- Many people in the portals at the same time, and reports beside payments.

## 2L Security

| What | Proven by | Limits |
|---|---|---|
| Every operation refuses somebody who did not sign in, a wrong key and a user without a role | `TestEveryOperationAsksForARight` goes over the whole agreement, so a new operation is in it too | |
| Somebody with all rights at one branch sees nothing of another | `TestAnotherOfficeAtTheCounter`, `TestAnotherOfficeAndLoans` read about 150 addresses. An address that is open to everybody has to be named in the test | Once, all requests of the other tests, changes too, were also repeated by such a person: nothing was open |
| A small Excel file cannot fill the memory or the database | `TestReadRefuses` of `platform/sheet`, `TestALongTextIsCut`. Both were possible before | |
| Passwords and codes cannot be guessed | Read again, with the tests of 1D: 5 wrong tries lock, a limit for each address, the same answer for unknown users | |
| Queries of reports cannot leave their offices, write or call other functions | Read again: a list of allowed functions, a login that sees only views, a transaction that only reads | Who writes reports can write one that needs much memory. A time limit stops it, and a second person approves reports |
| Headers of the portals and the core | Read: strict content rules with a new number for each page, no framing, HTTPS only | |

- `govulncheck` finds nothing in the backend. Two packages with known faults that we do not reach were updated all the same.
- `npm audit` finds nothing in the portals. In the build tools of the client app it finds 7, 2 of them high, for which there is
  no newer version that fits. They are not in the portals.
- Images, compared with the public list of known faults (OSV) on 26 December 2026: the images of the programs and
  portals, PostgreSQL and the Vault have none with a mended package. HAProxy has four in `busybox`, a tool in
  the image that it does not use; take the next image when it comes.

Not done: a test by an outside company, the live setup on real servers, the images for monitoring, and the phone apps.

## 2L Rehearsal of a first branch

`deploy/environments/try-out.sh` makes a copy from nothing and plays five weeks of a small institution in it, with
20 staff who sign in and ask and approve like people do: the setup wizard, 60 clients with savings, deposits
and loans of an old system, drawers and vaults each day, new clients, groups with collection sheets, loans up to
the credit committee, money by name, complaints, promises to pay, small withdrawals, provisions, a closed month
and every night. Guide for whoever tries it: `docs/guides/try-out.md`. It also opens
online banking, and the client app and the field app as pages in the browser on ports of their own (8081 and 8082), with three clients who can join.

| Criterion | Proven by | Limits |
|---|---|---|
| A11.8 old loans, savings and deposits come in, and their sum is the sum in the books | The script compares savings, deposits and loans of all clients with the ledger after the import and again after five weeks, to the cent | 60 invented clients. Real files of the old system were not seen |
| The setup wizard ends with every step done | The script stops when a step is still open | The answers are samples |
| Every page opens for each kind of staff | All pages of 13 roles were opened in a browser at phone size, and what failed was mended | Done by hand once, not in the checks |
| A copy can be tried without a machine of one's own | `.devcontainer/devcontainer.json`, tried with the program that GitHub uses for it: 9 minutes the first time, half a minute after a stop, over https with another name | Not tried at GitHub itself |

What the rehearsal found and what was mended: files could not be imported outside of the tests, because the program
had no right to temporary tables; the first page of both portals had no rule against foreign scripts; the
accountant could not read the base currency; managers, loan officers and the committee saw an empty Portfolio at risk; links on Loans to approve led to a wrong address; a request that
somebody may not open gave an empty page; after six sign ins in an hour a person had to wait although each code was
used.

Limits:

- **No month in a real branch yet.** That is the owner's decision, after trying it by hand.
- It takes ten minutes, so it does not run with every change.
- Written for tests only: the script reads the codes from the answers, which a live copy never gives.

## 3A Partners, the first part

Administration, Partners, Integrations: the register of partners, their settings in versions, the list of banks and
wallets, and which partner is used for what. Decision 43 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A partner is added with its type, contacts and contract, and a second person approves | `TestPartners`, `partners.spec.ts` in the browser, at computer and phone size | |
| The direction of each service is set and seen from our client | `TestPartners`: money cannot be set to go the wrong way | |
| New settings count from a time on, older ones stay and can be used again | `TestPartners`, `partners.spec.ts` | |
| Settings that can never work are refused: 33 cases | `TestPartners` | |
| Passwords are not in the settings | `TestPartners`: a fixed value for a field with such a name is refused | The name decides. A password under a harmless name is not found |
| Banks and wallets with the form of their account numbers, and the partner for each amount | `TestBanksAndChoices`, `partners.spec.ts` | |

Limits:

- There is no contract with any partner, so every setting in the tests is invented.

## 3A Partners, the second part: money goes out

The partner program, tests, start and stop of a partner, payments from the counter to another bank or wallet, and the
money that lies with a partner. Pages: Administration, Partner integrations; Accounting, Prefunded accounts and
Partner payments; Teller, To another bank. Decision 44 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A11.10 no answer: the money is held, the partner is asked again, and it ends paid or given back | `TestPaymentWithoutAnswer`, `cash.spec.ts` | |
| A19.2 the name and the total are shown before the client says yes | `TestPaymentToAnotherBank`, `cash.spec.ts` | At the counter only. The client app comes later |
| A19.4 the finished message can be seen, and an unknown code never counts as paid | `TestPreview`, `TestPartnerStartsAndStops`, `TestPaymentWithoutAnswer` | |
| A19.5, A19.11 real payments start only with all accounts, passed tests, the secret in the Vault and a second person | `TestPartnerStartsAndStops`, `TestPartnerNeedsItsSecret`, `partners.spec.ts` | |
| A19.6 every entry balances | `TestPaymentToAnotherBank` | |
| A19.7 two payments of 700 with 1,000 free: one goes, one is refused and costs nothing | `TestSecondPartnerAndMoney` | |
| A19.8 loading needs a second person; low money warns and then stops payments | `TestSecondPartnerAndMoney`, `partners.spec.ts` | The transfer at our own bank is made by hand |
| A19.9 over a limit or outside the hours: refused before any money moves | `TestPaymentToAnotherBank` | |
| A19.10 the second partner only when the first one surely did not get it | `TestSecondPartnerAndMoney` | |
| A19.12 a service stops by itself after failures, and the record hides names, numbers and keys | `TestPaymentWithoutAnswer`, `TestTheRecordHidesPeople` | |
| A19.16 a payment ends by the settings with which it began | `TestPaymentToAnotherBank` | |
| A25.12 a stopped partner gets nothing more, and only an approval opens it again | `TestPartnerStartsAndStops`, `partners.spec.ts` | |

Limits:

- **No real partner was ever connected.** There is no contract. Everything was tried against partners that we play ourselves.
- The program speaks JSON, XML, ISO 20022 and ISO 8583 messages. Real switches differ in details, so each one needs its own
  settings and tests. Files by SFTP came with the seventh part.
- Settlement with the partner, matching, returns and bills are not there yet.
- When money cannot be given back because the account was closed meanwhile, the payment stays on hold and is tried again.
- An institution that exists already must give its roles the rights "Payments to other banks".

## 3A Partners, the third part: money comes in

The door through which partners ask us, money from other banks for our clients, and its list. The agreement that a partner
reads is `contracts/partners/partner.yaml`. Page: Accounting, Partner payments, Money that came in. Decision 45 says why it
is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A19.3 a partner that only takes money brings none, and hears that the service is off | `TestHowAPartnerPaysIn` | The other way round and the returns: see the fourth part |
| A19.11 before real money comes, one signed test payment of the partner must have arrived | `TestPartnerNeedsItsSecret`, `TestHowAPartnerPaysIn`, `partners.spec.ts` | The test of a return: see the fourth part |
| A19.15 a wrong signature, an unknown address or a repeated reference makes no new payment | `TestTheDoorForPartners`, `TestManyTries`, `TestMoneyComesIn` | |

Limits:

- **No real partner ever asked.** Everything was tried with messages that we signed ourselves.
- The agreement is ours, in JSON. A switch that pushes ISO 20022 or ISO 8583 messages to its members needs its own
  translation before it can bring money.
- The number of requests in a minute is counted in each of the two partner servers, so a partner can reach up to twice
  its limit.
- The entry for partners is checked in its settings only. It was not tried on live machines.

## 3A Partners, the fourth part: money that goes back, and disputes

Money that a partner gives back, money that we send back to its sender, and disputes with a last day. Pages: Accounting,
Partner payments (the payment, the money that came in, and Disputes). Decision 46 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A19.3 returns work with a partner that only takes money and with one that only brings it, and a partner that only brings money gets no payments | `TestAPartnerGivesMoneyBack`, `TestMoneyGoesBackToItsSender` | |
| A19.11 sending back needs a test that passed | `TestMoneyGoesBackToItsSender`, `partners.spec.ts` | |
| A19.14 a return never pays back more than the first payment, and each dispute has a last day | `TestAPartnerGivesMoneyBack`, `TestMoneyGoesBackToItsSender`, `TestDisputes`, `cash.spec.ts`, `partners.spec.ts` | |

Limits:

- A dispute after its last day is marked as late in the list. No message goes to the person who looks after it yet.
- A dispute has no papers of its own. They can be added to the client.
- When the account was closed after a payment, the partner cannot give the money back to it. It gets a refusal, and a
  person has to decide.
- Roles of an institution that runs already do not get the new rights by themselves. They are given in the role matrix.

## 3A Partners, the fifth part: settlement and reports

What is open with each partner, the transfer that settles it, and the reports of a partner beside our payments. Page:
Accounting, Partner settlement. The report is loaded as the file "Report of a partner for payments". Decision 47 says why it
is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A19.6 after a settlement the clearing accounts are empty | `TestSettlement` | |
| A19.13 a report with one missing, one extra and one different amount shows exactly these three lines | `TestReportOfAPartner`, `partners.spec.ts` | |
| A19.21 money that comes back after the settlement is taken off the next one | `TestSettlement` | Proven for payments. Bills come with the billers |

Limits:

- A wrong settlement cannot be taken back with a button. An entry by hand corrects the books.
- Nobody is reminded when the settlement time of a partner has come.
- The report must have our column names. Reports in the own form of a partner have to be changed first.
- Payments that ended before this version have no moment of their end. There are none in a live system.

## 3A Partners, the sixth part: bills

Bills of power, water, schools and others, paid from the account of a client at the counter. Pages: Counter, Bills in the
branch portal, and Accounting, Billers in the office portal. The file of a biller is loaded as "Open bills of a biller".
Decision 48 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A3.4 name, amount, due date and fee are shown before money is taken, and the receipt has the reference of the biller | `TestBillReadLive`, `cash.spec.ts` | From an account. Cash of visitors comes with 3G |
| A8.10 a bill that was paid cannot be paid again | `TestBillReadLive`, `TestBillsOfAFile` | In the channels that exist now |
| A19.18 each of the three ways works | `TestBillReadLive`, `TestBillsOfAFile` | With a biller that we play ourselves |
| A19.19 a wrong number, or a part, extra or late payment that the biller does not allow, is refused before the payer is charged | `TestBillReadLive`, `TestBillRules` | |
| A19.20 50,000.00 less 200.00 gives 49,800.00 for the biller, less our commission | `TestBillSettlement` | |
| A19.21 a bill that comes back after the settlement is taken off the next one, and the payer has the money once | `TestBillSettlement` | |

Limits:

- No contract with a biller exists, so no real biller was ever asked.
- The name of the customer number is in English only. The other languages come with the menus (3B).
- There is no tax on our commission yet. An accountant has to say whether there is one.
- There is no last day after the due date. A biller takes late bills, with or without a charge, or refuses them.
- Files are uploaded, or fetched with a button (seventh part). Nothing loads them alone.

## 3A Partners, the seventh part: files and copies of settings

Partners that take and leave files over SFTP, a button that fetches the file of the day, and settings that go from the test system
to the live one as a file. Pages: Administration, Partner integrations (Settings and Versions), Accounting, Billers and Accounting,
Partner settlement. Decision 49 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A19.1 a partner with files is made, tested and used by settings alone | `TestFiles`, `TestPartnerWithFilesAndCopies` | With a server of our own, in the test |
| A payment leaves one file or none, and never a second one | `TestFiles`, `TestFilesThatNeverLeft` | |
| We never sign in on a server whose key is not in the settings | `TestFilesThatNeverLeft` | |
| Settings go to another system (feature 19.17), and passwords and keys do not | `TestPartnerWithFilesAndCopies`, `partners.spec.ts` | |
| A19.18 the file of a biller is fetched, tried and approved | `TestBillFileIsFetched` | |

Limits:

- No real server of a partner was tried.
- A file has one payment. A partner that wants many payments in one file needs something new.
- Files are CSV with one line of headings. Signed or encrypted files (PGP) are not built.
- Nobody is reminded that a file of the day has not come. The Billers page shows the last day.
- While tests run, the test server of the partner must answer within the waiting time of the settings.

## 3D Registered phones of clients

The core knows the phone of each client, and a door for the program of the client app, which comes with 3E. Pages in the office
portal: the tab Phones of a client, the page of one phone, and Administration, Client phones with alerts, all phones and rules.
Decision 50 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A23.1 after the first sign in the phone is kept with number, model, versions and time | `TestClientJoinsWithAPhone` | What is recorded and why is told in the app (3E) |
| A23.2 each sign in, payment and change can be followed to one phone | `TestPINOfAClient`, `TestBlockedAndChangedPhones` | Payments from the app come with 3G. The record for them is there |
| A23.3 a new phone with password, code and PIN alone sees nothing and sends nothing | `TestNewPhoneOfAClient` | |
| A23.4 the old phone hears of a new one and can stop it | `TestNewPhoneOfAClient` | By SMS and a question in the app. Push messages come with 3E |
| A23.5 the lower limit holds also for several payments | `TestNewPhoneOfAClient` | |
| A23.6 a second phone signs the first one out, and too many clients on one phone wait for a check | `TestNewPhoneOfAClient`, `TestManyClientsOnOnePhone` | |
| A23.7, A23.8 a blocked phone is out, money still comes in, and it opens only after an identity check | `TestBlockedAndChangedPhones`, `phones.spec.ts` | |
| A23.9 a copied number does not open the account | `TestClientJoinsWithAPhone` | |
| A23.10 a changed system does what the settings say, with an alert | `TestBlockedAndChangedPhones`, `phones.spec.ts` | The app says it itself. The check by Google and Apple comes with 3E |
| A23.11 staff see the last 4 signs, and a look at the whole number is in the trail | `TestClientJoinsWithAPhone`, `phones.spec.ts` | |
| A23.12 old phones are deleted after the set time | `TestManyClientsOnOnePhone` | What the app asks of the phone is checked in 3E |
| A23.13, A23.14 joint and company accounts never open in the app | `TestClientJoinsWithAPhone` | |
| A10.5, A10.15 six digit PIN, locks, and a session that ends | `TestPINOfAClient` | |

Limits:

- There is no app yet that uses the door. The tests play the phone.
- How many tries one internet address may make is limited by the program for clients (3E).
- Phones of the staff for the field app are in 3L.
- Staff compare the face with the ID by eye. No program does it.
- Roles of an institution that runs already do not get the new rights alone. An administrator gives them in the role matrix.
- Alerts are shown on the page and as a number there. Nobody gets an SMS about them.

## 3B Menus and forms

In the office portal: Administration, System, All, then Menus and Forms of billers. In the branch portal a teller pays a bill with
the form of the biller. Decision 51 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A20.1 an item can be added, moved and removed, and opens the right thing | `TestMenuVersions`, `menus.spec.ts` | |
| A20.2 a form with a wrong length, type or missing field is not sent, and the partner gets the fields as mapped | `TestFormOfABiller`, `cash.spec.ts` | |
| A20.3 who does not fit the rule does not see the item and is refused at its address | `TestWhoSeesAnItem`, `menus.spec.ts` | For staff the rights decide at the address of the core, and the menu closes the page |
| A20.4 a name that is missing in a language shows the main language and is listed | `TestMenuRules`, `menus.spec.ts` | |
| A20.5 a published menu is in open programs within 5 minutes, and an older one comes back with one action | `TestMenuVersions`, `menus.spec.ts` | Portals ask each minute. The client app comes with 3E |
| A20.6 "not available now" within a minute after the service stops | `TestWhoSeesAnItem` | |
| A20.7 a page for simple phones that is too long is not published | `TestMenuOfSimplePhones`, `menus.spec.ts` | |

Limits:

- The menus of the client app, of online banking and for simple phones can be published, but the programs that show them come later.
  There is no contract for a short number (USSD) yet.
- A mini app is not the target of an item: they have a list of their own (3H). Menus for agents and for companies come with their portals.
- An item has a place in the list and an icon. Other layouts cannot be chosen.
- A form does not choose what stands on the receipt, which shows everything that was filled in. A payment that repeats itself is not
  part of a form.
- Roles of an institution that runs already do not get the new rights alone. An administrator gives them in the role matrix.

## 3C Alias and extra numbers

In the office portal: the tab Aliases of a client, the page of one alias, the tab Extra numbers of the savings account of a
company, and Administration, Partners, Alias with the rules, all aliases and the national list. In the branch portal a teller
sends a transfer, a deposit or a payment to another bank to an alias. Decision 52 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A21.4 money for an extra number enters the real account with the reference of the payer | `TestExtraNumbers`, `aliases.spec.ts`, `cash.spec.ts` | |
| A21.5 an alias that is too short, too long, forbidden or used is refused with a reason | `TestAliasRules`, `aliases.spec.ts` | |
| A21.6 it works only after the proof, pauses when the phone number changes, and its account can be changed at any time | `TestPhoneAlias`, `TestAliasesInTheApp` | The screens of the app come with 3E to 3G |
| A21.7 the sender sees a partly hidden name and no account number, and too many searches are stopped | `TestPhoneAlias`, `cash.spec.ts` | |
| A21.8 the national list gets nothing without a yes, and a removed alias stops there too | `TestNationalList` | Tried with a partner that we play ourselves. There is no contract with a national list |
| A21.9 a private name is seen only by the client who made it | `TestAliasesInTheApp` | The screens of the app come with 3E to 3G |

Limits:

- About 20 aliases are compared with the list every 5 seconds, which is about 345,000 in a day. An institution with more aliases
  on the list needs several days for one round.
- A QR code of an alias is made by the core, but the picture of it comes with the client app.
- Cash cannot go to an alias of another bank.
- The list must answer one question for each alias. A file with all aliases is not built.
- Roles of an institution that runs already do not get the new rights alone. An administrator gives them in the role matrix.

## 3E Client app: join and sign in

The app (`frontend/apps/client-app`) asks only the client program (`backend/client`). Their agreement is `contracts/api/client.yaml`.
Decision 53 says why the program is built like this, decision 54 why the app is.

| Criterion | Proven by | Limits |
|---|---|---|
| A8.1 join with phone, code and ID, wrong tries are limited | `frontend/apps/client-app/tests/signin.spec.ts` through the screens, with staff who allow the phone; `TestTheProgramForClients`, `TestEverythingIsCarried`, `TestWhoIsRefused`, `TestClientJoinsWithAPhone` | The steps in the app take a few minutes. How long the client waits depends on the staff who look at the pictures |
| A8.8 a new phone proves who it is, and a lower limit counts for some days | `signin.spec.ts` (the old phone says yes, the limit is shown), `TestNewPhoneOfAClient` | |
| A8.13 rules of the PIN | `signin.spec.ts` (easy PIN, two that differ, wrong PIN, new PIN with password and code), `TestPINOfAClient` | |
| A8.14 every text in seven languages, a change works at once | `packages/languages/src/texts.test.ts`, `signin.spec.ts`, `TestLanguageOfTheApp`, `TestStartAndSettings` | **Not finished:** Afar has no texts and is not offered. The other five were written by a computer and no native speaker has read them |
| The program runs beside the others, with its own database and login, and reaches the core | `tests/end-to-end/message_test.sh`, `tests/end-to-end/live/system_test.sh` | |

Limits:

- The browser plays the phone in the tests. The Android app was built for a test from the same source, with the part that keeps the key in the phone, and nobody has opened it on a real phone yet.
- The part for iPhone (`modules/phone-key/ios`) was never compiled, because that needs a Mac.
- No push messages yet. They need an account at Google and at Apple.
- The app does not prove to Google or Apple yet that nobody changed it. That needs the same accounts. What the app says about itself
  (version, changed system) can be forged by a person who changes the app. The key in the chip and the proofs cannot.
- Not in a store. That needs the accounts, a page about data protection and the signing key of the institution.
- The pages of the preview for payments and budgets come back with real data in 3G.
- The database of the client program is in the same servers as that of the core, so the same backup and the same copy at the second
  site hold it.
- Vault keys of the client program turn by themselves every 90 days. The page Vault in the office portal does not turn them by hand.
- An installation that runs already needs the new database, the Vault access and one release of the client program, as
  `deploy/live/README.md` says.

## 3F See and apply

In the client app: Home, Accounts, Apply and More, with loans, the mini statement, requests, guarantees, messages, help, branches and
the own data. In the office portal: Back office, Requests from the app, and the table "What the client allows" on the page of a
client. Decision 55 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A8.2 balances show what can be used and equal the ledger | `TestStatementInTheApp`, `frontend/apps/client-app/tests/pages.spec.ts` | |
| A8.3 the full cost before applying, the status after | `TestAskingInTheApp`, `pages.spec.ts` | The facts of a loan are still signed at the branch |
| A8.6 a guarantor agrees in the own app or at the branch, each message can be read again | `TestAskingInTheApp`, `TestHelpInTheApp`, `pages.spec.ts` | The yes of a guarantor was not tried through the screens, only in the core |
| A8.9 a complaint gets a number at once, own data can be seen and corrected, permission taken back | `TestHelpInTheApp`, `pages.spec.ts` | A phone number changes only at a branch |
| A8.15 every message stands in the app, also when SMS is off | `TestHelpInTheApp` | |
| A8.16 start plus in less out equals the end, and both equal the core | `TestStatementInTheApp` | |
| A8.17 days that cannot be chosen, and messages for wrong days | `TestStatementInTheApp`, `pages.spec.ts` | |
| A8.18 only own accounts, a time without payments says so | `TestStatementInTheApp` | |
| A8.19 the PDF opens with the password, holds the same lines, its number is found and a changed file is not | `TestStatementAsAFile`, `pages.spec.ts` | The page for checks is only in English |
| A8.20, A8.21 hidden amounts, each button shows one thing | `pages.spec.ts` | |
| A8.23, A8.24 fancy and light | `pages.spec.ts`, `signin.spec.ts` | |

A8.22 ("Not enough" when amounts are hidden) belongs to paying and comes with 3G.

Limits:

- Saving and sharing the PDF was tried in a browser and never on a real phone.
- The app shows data only with a connection. Nothing is kept for later, on purpose.
- The fingerprints of the PDF files are kept without an end.
- The new texts in French, Amharic, Tigrigna, Oromic and Somali were written by a computer too, also those of the PDF. A person who
  speaks the language must read them.
- Roles of an institution that runs already do not get the new rights alone. An administrator gives them in the role matrix.

## 3G Pay

In the client app: Send money, Another bank, Bills and airtime, Scan to pay, Receive money, Pay this loan, My payments, My short names,
My cards and Budget. In the branch portal: Bills, Pay in cash, and Give cash back. Decision 56 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A3.4, A8.4 name, amount, due date and fee before the money is taken, a bill is paid once | `TestPayingFromThePhone`, `TestBillReadLive`, `frontend/apps/client-app/tests/pay.spec.ts` | |
| A3.11, A3.13 a visitor pays a bill in cash, and fetches it once in any branch when it was not paid | `TestBillOfAVisitor`, `frontend/apps/branch-portal/tests/cash.spec.ts` | No limit of their own beyond the limits of the company |
| A3.12, A8.7 "being checked" and never "paid" without an answer, then paid or returned | `TestPayingFromThePhone`, `TestBillOfAVisitor`, `TestReceiptAsAFile`, `pay.spec.ts` | |
| A8.12 the prepaid code is shown and can be opened again | `TestPayingFromThePhone`, `pay.spec.ts` | |
| A8.22, A26.6 "Not enough" without the balance, the app never changes the card alone | `TestPayingFromThePhone`, `pay.spec.ts` | |
| A26.1, A26.2, A26.4, A26.8 cards, and the one that pays by itself | `TestCards`, `pay.spec.ts` | The note that the card was lost was not looked at in a browser |
| A26.3, A26.5, A26.7 the card is filled in, or asked each time, and can be changed in each payment | `pay.spec.ts` | Tried for a person, a bill and another bank. A loan uses the same parts and was not tried through the screens. Mini apps come with 3H |
| A26.9 to A26.12 budgets count to the last cent, and the note before paying | `TestBudgets`, `pay.spec.ts` | Only payments in the currency of the country |
| A26.13 one message for each level, without an amount | `TestBudgets`, `TestBudgetIsToldLater` | A level could be told twice if an answer gets lost |
| A26.14 no staff page shows cards or budgets | `TestCards`, `TestBudgets` | |

Limits:

- All partners are played by ourselves. There is no contract, so no real payment left the system.
- The camera was never tried on a real phone. In a browser the app reads the text of a code and no picture.
- The QR code is our own. A national code can be added when its rules are known.
- The receipt as PDF has no password, because it shows one payment and is made to be shown.
- An institution that runs already must choose the account "Cash for bills that came back" before visitors can pay bills.
- The new texts in French, Amharic, Tigrigna, Oromic and Somali were written by a computer. A person who speaks the language must read
  them. Afar is missing.

## 3H Mini apps

Apps of other companies that open inside the client app and are paid on our own screen. Pages: Administration, Partners, Mini apps in
the office portal, and Mini apps in the client app. How a company connects stands in contracts/partners/partner.yaml. Decision 57 says
why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A24.1 it appears only after a second person approved it, and is gone within a minute after it was turned off | `TestMiniApps`, `mini-apps.spec.ts`, `miniapps.spec.ts` | |
| A24.2 no money without the PIN on our own screen, and the amount shown is the amount taken | `TestMiniApps`, `miniapps.spec.ts` | With the fingerprint not tried on a real phone |
| A24.3 the same order ten times is paid once, with the same answer | `TestMiniApps` | |
| A24.4 limits, blocks and a blocked phone also stop it | `TestMiniApps`, `TestBlockedAndChangedPhones` | It is the same way as for every payment from the app |
| A24.5 refunds never pass the first amount and go to the same account | `TestMiniApps` | |
| A24.6 the settlement is the payments less refunds and fees | `TestMiniApps` | Matching with a file of the company is the one of 3A |
| A24.7 the company gets no PIN, balance or phone, and a name or number only after a yes | `TestMiniApps`, `TestTheDoorForMiniApps`, `miniapps.spec.ts` | |

Limits:

- No contract with a company exists. The tests play a ride company, and nothing of it is live.
- The page inside a real phone (Android or iPhone) was never tried. In the tests it stands in a frame of a browser.
- A page cannot use the camera or the place of the phone.
- Existing installations must give their roles the new rights for mini apps.
- The menu builder cannot point to one mini app. The app shows them by the place that the office portal gives them.

## 3I Wallet and phone loans

A mobile wallet that a client opens alone, and loans that are taken on the phone: money into an account, a bill or an order that is
paid later, and an advance that a share of the sales pays back. Pages: Accounting, Partners, Mobile wallets, and Administration,
Products, Loans on the phone in the office portal. In the client app: Mobile wallet, Loans on the phone, Pay later and Give the loan
back. Decision 58 says why it is built like this.

| Criterion | Proven by | Limits |
|---|---|---|
| A13.4 the account cannot pass the balance and payment limits of its client level | `TestWalletOnThePhone` | |
| A13.4 all wallets equal the money held for them | `TestWalletOnThePhone`, `wallets.spec.ts` | The core compares its own books. Whether the bank has the same is the matching of 2F |
| 12.13 a small loan by phone, with the facts before the yes, which grows when it is paid well | `TestLoanOnThePhone`, `wallet.spec.ts` | |
| 12.13 buy now and pay later | `TestPayingLater`, `wallet.spec.ts` | Only bills and orders of mini apps, not payments to a person |
| 12.13 advance that the sales pay back | `TestAdvanceOnThePhone` | Counts what others paid into the account. Shops of their own come with a later stage |

Limits:

- No installation has these loans or a wallet by itself. Two persons must make the products, the ledger accounts and the rules first.
- The rules that decide a loan are simple: money that came in, loans that were paid well, level, time as a client, late loans and a new
  phone. There is no score of a credit bureau in them, and nobody has tried them with real clients. A product that wants a report of
  the bureau cannot be given on the phone.
- The facts are shown in the language of the client only when the institution wrote its words for it. Otherwise the app says so.
- When several offers for paying later fit a bill, the app takes the first one in the order that the office portal gives them.
- The night books the difference between wallets and held money only in our books. It never moves money at a bank.
- When a returned payment is not whole, or something was paid on the loan, the loan goes on, and the client has the money.
- Existing installations must give their roles the new rights for mobile wallets and loans on the phone.

## 3J Online banking

The same services as the app, in a browser, under `/online` at the address for clients. New against the app: payments that repeat
themselves, a list of the charges, a statement each month that waits there, a sheet for the tax office, surveys, an authenticator app
with recovery codes, and a smaller limit for new receivers. Office portal: Administration, Client phones, Online banking. Decision 59
says why it is built like this. Pictures were looked at on a computer and in the width of a phone.

| Criterion | Proven by | Limits |
|---|---|---|
| A9.1 signing in needs a code of the authenticator app or by SMS; who does nothing is signed out | `TestOnlineBanking`, `signin.spec.ts` of the online portal | No SMS company yet, so the code stands on the screen of a test copy |
| A9.2 balances like in the app; the statement can be saved | `TestPayingInOnlineBanking`, `pay.spec.ts` of the online portal | |
| A9.3 a new receiver has a lower limit; a repeating payment can be stopped | `TestPayingInOnlineBanking`, `pay.spec.ts` | The limit counts only online, not in the app |
| A9.4 an application that was started here goes on in the app | `pay.spec.ts` | Changing means a new application, then the old one is taken back |
| A9.5 what the app has is here too, unless the menu builder turns it off | `menu.test.ts` of the online portal, `pages_test.go` | Scanning a code and exchange of money are only in the app |
| A9.6 a payment to somebody else is refused without a new code; own accounts and the own loan need none | `TestPayingInOnlineBanking`, `pay.spec.ts` | The SMS does not say which payment the code is for |
| A9.7 the statement is the same here, in the app and at a branch | `TestPayingInOnlineBanking` | The branch is compared by the balance |
| A8.10 name, amount, day and fee before the payment; a paid bill is never paid again | `TestBillReadLive`, `TestPayingFromThePhone`, `pay.spec.ts` | The app and online banking use the same program for this |
| A8.11 after a refusal the money is back within a minute; without an answer it stays on hold | `TestPayingFromThePhone` | The same program as online. Only with a played partner |

Limits:

- Joint accounts and accounts of companies cannot be used. The portal for companies comes with a later stage.
- The PIN can be changed only in the app. Who has no app has no PIN.
- Who forgot the password needs a recovery code or the app. Without both, the client registers again with the ID.
- A repeating payment goes only to an account of this institution. The first one to somebody else counts for the limits on the day when
  it is set up.
- "Earlier statements" are those that were made by themselves each month. Others are made again when they are wanted.
- The sheet for the tax office has the numbers of our books. No tax adviser has looked at its form.
- Mini apps run in a frame of the page. Nobody has tried one of a real company.
- No browser other than Chromium was tried.
- People who speak the languages must read the 235 new texts.
- Existing installations must give their roles the rights for the rules of online banking.

## 3K Automatic and bulk messages

One message to all clients, to clients of some offices or to members of some groups, and messages that go out by themselves. Office
portal: Back office, Bulk notifications, with the tabs Messages, Automatic, and Price and speed. Decision 60 says why it is built like
this. Pictures were looked at on a computer and in the width of a phone.

| Criterion | Proven by | Limits |
|---|---|---|
| A1.19 people and SMS cost stand there before sending; nothing leaves before a second person agrees, and the check cannot be switched off | `TestBulkMessage`, `bulk.spec.ts` | The cost is the most it can be, because clients can switch SMS off |
| A1.20 nobody gets it twice after a pause, a stop or a failure; the result for each way; codes are not slower | `TestBulkPauseAndStop`, `TestBulkIsNeverSentTwice`, `TestBulkDoesNotSlowOthers`, `bulk.spec.ts` | Only with the played companies. "Opened" is known only in the app, "arrived" not for email |
| A5.9 an automatic message goes out once for each event or day, and offers skip clients without a yes | `TestAutomaticMessages`, `bulk.spec.ts` | |

Limits:

- No message on the locked screen of a phone: that needs accounts at Google and Apple.
- Nobody has set the price of an SMS. Until then a message with SMS cannot be counted or sent.
- A message that broke off on its way counts as failed and is not sent again.
- Automatic messages go to all clients that fit, not to chosen offices.
- A loan that is paid out later than the chosen days before its first payment gets no message for that payment.
- Counting with 10 million clients was not measured.
- Existing installations must give their roles the rights for these messages.

## 3L Field app

The app of the loan officers (`frontend/apps/field-app`) works a whole day without a connection. It asks the core through an own door, `/field/`.
Office portal: Administration, Field phones; Back office, Field work. Branch portal: Field work for the supervisor and the branch manager, who also lets the phones of the branch in.
Decision 61 says why it is built like this. Pictures were looked at in the width of a phone.

| Criterion | Proven by | Limits |
|---|---|---|
| A7.1 after a day without a connection every entry is sent once and in order, also when the connection breaks in the middle | `line.test.ts` with 40 entries and a break at every step, `field.spec.ts` with a broken answer again and again, `TestFieldCash` | |
| A7.2 the visits of today open without a connection | `field.spec.ts` | At most the clients and groups of this officer |
| A7.3 clients, groups and loans pass the same checks as in the back office, with photo and signature | `field.spec.ts`, the same addresses of the core | A paper photo needs a good camera; the office can send it back |
| A7.4 collected less handed over is what the officer holds | `TestFieldCash`, `field.spec.ts` | Without a connection the office does not know the newest entries |
| A7.5 no withdrawal without a connection, with a clear message | `field.spec.ts`, `TestFieldCash` | |
| A7.6 approvals and reports say how old they are without a connection | `field.spec.ts` for what waits for a yes | Reports show the same line, and only those that were opened before |
| A7.7 the app locks itself; a blocked phone loses its data at the next connection and cannot sign in | `TestFieldPhones`, `field.spec.ts` | A phone that never connects keeps its encrypted data |
| A7.8 the PIN works only where password and code were given once, and 5 wrong tries need them again | `TestFieldPhones`, `field.spec.ts` | |
| A11.5 two phones change one client and no entry is lost | `TestFieldTwoPhones`, `merge.test.ts`, `line.test.ts`, `field.spec.ts` | An email changed to one with the same first letter at the same company is not seen as a change |

Limits:

- No real phone was tried, neither its camera nor its safe. The iPhone part was never compiled. The app is in no store.
- Native speakers must read the translations. Afar is missing.
- A client reads the SMS only after the teller has counted. The payment has the day on which the teller counts.
- Who paid for a client is only written down.
- Talks and promises about late loans can be written outside, other steps for late loans cannot.
- Names and the day of birth change only at the branch.
- A phone that is replaced is blocked, and what was not sent from it is lost.
- No map, and no record of where an officer is.
- Existing installations must choose the account for cash that officers pay out, and give their roles the new rights.
