# 9. Ledger (piece 1I)

- **The database keeps the books right**, not only the program. An entry whose
  debit and credit differ for one office and one currency is refused when it is
  saved, whoever sends it. Entries and lines are never changed or deleted.
- **The books of each office fit on their own.** When an entry touches two
  offices, the system adds the two lines "between offices" by itself.
- **A mistake is reversed, never changed.** The reversal is a new entry with
  today's business date, and shows the entry that it takes back. By hand only
  entries made by hand and opening balances are reversed; what a loan or an
  account booked is taken back there. A closed (disabled) account still accepts
  a reversal.
- **Entries by hand go back 31 days at most**, until periods can be closed
  (stage 2).
- **Opening balances** are booked once for each office and currency, on any past
  day. A wrong list is reversed and booked again.
- **The amount decides who may do it.** A role has a largest amount. It counts
  for the person who makes the entry and for the one who checks it. Until there
  are exchange rates, an amount in another currency counts as larger than every
  limit.
- **New starting role "Finance manager"**: checks what the accountant makes.
- **The chart of accounts in the start file is a sample.** The institution gives
  its own before the first real entry.
- **Numbers of entries can have gaps**, because a refused entry used its number.
- **No total is kept on a ledger account**, because every payment would wait for
  it. The worker adds up new lines every few seconds, and a screen adds what is
  not counted yet. So a balance on a screen is always complete.
- **Balances of customers are in a small table of their own**, never below zero
  unless the account allows it. An account that gets very many payments is marked
  busy: payments to it are lines, added up a moment later.
- **A business date lies at most 7 days after the day of the booking.** The key
  says in which month a line is stored, so nobody looks in the wrong place.
- **Two groups of the core.** Screens and heavy work are the same program in
  different containers, with own processor, memory and database connections. A
  long night job cannot take the place of the screens.

## Measured

On the test machine: 4 processors shared by the program, the test and the
database, 4 payments at a time, each with its request, audit line, entry, two
lines and two balances.

One million payments were sent, while the totals were counted beside them:

| | |
|---|---|
| Done | 902,377 |
| Refused, because the account had not enough money | 97,623 |
| Time | 29 minutes, 517 a second |
| Afterwards | debit equals credit for each office and currency; the balances of all clients together are what they were, to the cent |

The target for the busiest moment is 1,700 a second. **This is not proven yet**:
the test machine did other work at the same time. In the database one payment
takes about 1.2 ms, no payment waited for another, and the speed did not fall
as the tables grew. It is measured again with the day end (1L) and on the real
servers (2L).
