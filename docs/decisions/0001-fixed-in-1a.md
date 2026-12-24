# 1. What is fixed in piece 1A

These are hard to change once data exists.

1. **Separate databases.** Each institution has its own database. The address of
   a request decides which one, and the program refuses two institutions in one
   database, a database of somebody else, and one of another copy (test, live).
2. **Currency on every amount.** An amount is text plus currency in the API,
   `money.Amount` in Go and `platform.amount` in the database. The number of
   decimals (0 to 6) and the rounding rule belong to the currency and are data.
   Nothing rounds by itself. Splitting an amount never loses a cent.
3. **Record numbers and request numbers.** Both are UUIDs of version 7, which
   grow with time. The database makes record numbers. The sender makes the
   request number before the first try; it is accepted from 35 days back to one
   day ahead, and the answer is kept longer than that. After "too old", the
   sender asks for the status and never makes a new number.
4. **Real time and business date** are two columns. All days are saved in the
   Gregorian calendar; the Ethiopian calendar is only for display.
5. **Names of actions** are `module.record.verb`. The role matrix and the
   approvals use them. A name is never changed or used again.
6. **The form of an event**: see `contracts/events`.
7. **A place for the approval in every change.** `platform.change` has one row
   for each change, with the approval or the reason why there is none. The
   database refuses a change with neither.

Also agreed with the architecture work for 10 million clients:

- Tables that grow with every payment are split on their key: changes by month,
  requests and events by week. Parts are made about 120 days ahead. Clients,
  accounts and users are not split.
- A repeated request that arrives while the first is running waits for it, then
  gets its answer. If the first failed, the second does the work.
- Events are read in the order of their transaction. One long transaction,
  also in another database on the same server, holds back all readers, so
  transactions stay short. A logical restore gives new
  transaction numbers, so live is only restored from a physical backup.
- Lists use a cursor and a size limit. No page numbers and no exact totals.
- Only the owner of the database can change tables. The running program can not
  change or delete the record of a change, and neither can the owner without
  first removing a trigger.
- Calls between modules, foreign tables and floating point numbers are checked
  by `backend/tools/checkcode`, not by discipline.
