# 4. Offices, rules of countries and saving forms (piece 1D)

- **An office belongs to another from a date** (`office_place`). A past place is
  never changed, by rule of the database, so a report of last year shows the old
  district. Limits, reports and rights ask `office_and_below` and
  `office_and_above` with a date.
- **Levels never turn around.** An office belongs to an open office of a higher
  level, checked by the database, so no office can end up below itself.
- **Countries, currencies and their rules are data.** `deploy/start/ethiopia.json`
  is only the first filling. The decimals of a currency stay once it was active,
  the base currency of a country once it has an office.
- **Tax and pension have a start date.** A correction is a new date, because an
  old calculation must give the same result again.
- **Every record has a version.** A form that was opened before somebody else
  saved is refused with `changed_meanwhile`.
- **The sender makes the number of a new record** (UUID version 7), and saving is
  a PUT with version 0. A second try cannot make a second record.
- **The agreement checks each form** before the core sees it: required fields,
  lengths, known choices, and no unknown field. A refusal names the field.
- **One Save function for each record** checks and writes everything. 1H calls the
  same function after the approval.
- **The browser tests use the real core**, started by the Go test `TestScreens`
  with a made up user. No released program can skip the sign in.
