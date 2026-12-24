# What works today

| Piece | State |
|---|---|
| 1A Project base | Ready |
| 1B Vault and audit trail | Ready |
| 1C Office portal frame | Ready |
| 1D to 1Q | Not started |

## 1A Project base

| Criterion | Proven by | Limits |
|---|---|---|
| A11.2 the same request sent ten times is done once and gets the same answer | `platform/change`: ten one after the other and ten at the same moment, on PostgreSQL | With a sample payment. Repeated with a real ledger entry in 1I |
| A11.9 no release while a money or permission test fails; test copies have no real data | `.github/workflows/checks.yml`; `core/internal/app`: a test program refuses live data | The test sender for SMS comes in 1E. Release images are not stored anywhere yet |
| One server at a time, with a way back | `tests/end-to-end/release_test.sh`: no request lost in a good release, two bad releases go back by themselves | Only reading requests; the load test is in 2L |

Not there yet, on purpose:

- **Nobody can sign in.** Every operation that needs a user is refused until 1F.
- **No approvals.** Each change must name its approval or a reason. Until 1H the
  reason is "approvals_not_built"; 1H removes it.
- **Encryption between the servers** and the second site come in 1P. The Docker
  setup here is for dev, test and training. A live setup is refused without an
  encrypted database connection.
- Old weekly parts of the request table are not removed yet; the day end (1L)
  will do it.

## 1B Vault and audit trail

| Criterion | Proven by | Limits |
|---|---|---|
| A10.6 a secret changes without a stop | `platform/vault`: a program works on while its database login changes three times; `tests/end-to-end/vault_test.sh`: a new data key on running servers | |
| A10.7 personal data is not readable in a copy of the database | `platform/personal`; old values open after both keys were changed | There is no personal data yet. The first is a staff phone number in 1F |
| A10.8 the trail shows who, what, when and the values before and after | `platform/audit`; the database refuses a change without a line | The screen for it comes in 1G |
| A10.10 nobody can change the trail unseen | `platform/audit`: seven kinds of tampering by the database administrator are found, also a cut off end; refused attempts are found in the server log | Found by the daily check, not at once. The message to people comes later; now it is an alert in the log |
| R33 no money without the Vault | `platform/vault`: money stops after the set time | The first money movement is in 1I |
| The Vault closed, or lost and back from its backup | `tests/end-to-end/vault_test.sh` | One Vault, in containers. The live setup with three Vaults and five key holders comes in 1P |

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

- **Theme** (feature 5.21) shows a logo and colors but does not save them. Saving
  needs a second person and comes with 1H, tiles for each role with 1G.
- Pages that are not built say which piece brings them. In live they are hidden.
- The search finds pages only. Clients and accounts come with their pieces.
- The branch portal is made when it gets its first page, from the same parts.
- All texts are English.
