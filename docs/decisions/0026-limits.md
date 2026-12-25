# 26. Limits, special limits and client blocks (piece 2D)

**Two questions, one place.** The module `limits` answers before money leaves: does a
block stop this client, and is the amount within every limit? Accounts ask through
`Checks`, in the same transaction as the payment. The pages ask the same code when
somebody tries an amount, so the answer on the screen is the answer of the payment.

**What counts as money out.** Withdrawals, and transfers to other clients. Transfers
between the accounts of one client and share purchases do not count for limits. The
block levels "no money out" and "no access" stop those too. Incoming money and
loan repayments are never stopped.

**Which one wins.** First a block. Then a special limit. Then the lowest of all other
limits. When two leave the same amount, the lower limit is named. The screen always
says which one it was.

| Limit | Set for | Counts |
|---|---|---|
| Cash at the office | A branch or a district | Cash that is paid out there: one payment, one client in a day, the whole branch in a day |
| Clients of the office | A branch or a district | Cash that clients of the branch take out anywhere, and their transfers to others if the limit says so |
| Client level | The institution | What one client of this level takes out in a day |
| National Bank | The institution | Cash of a person or a company, in a day and in a month, at all branches together |

**Nothing has a counter of its own.** What was already taken comes from the movements of
the accounts, by business date and without payments that were taken back. So a
limit is right again after a correction, and there is no second number that can
differ from the books. Two payments of one client wait for each other, and so do
those of one branch when it has a limit for the whole day. Others do not wait.

**A limit of a district counts for each of its branches by itself.** It is not shared
between them. A branch may only be stricter than its district and the National Bank;
anything else is refused when it is saved.

**A limit is never changed, it is replaced.** The new one ends the old one at its start.
So the history says what counted on each day. A temporary limit must be lower than
the standing one, has an end, and afterwards the standing one counts again.

**A special limit belongs to a permit.** It needs the scanned permit, its number and
its last day, and a yes at head office. It counts for cash, in the base currency, and
takes the place of the National Bank limit, the client level and the standing limits.
It never helps against a block, a temporary limit or the limit of a whole branch
for the day. On the day after the last day it is over by itself. Cash that was taken with
the permit does not use up what the client may transfer.

**An exception is one payment.** One client, up to one amount, on one day within the next
30, after a yes of the next higher office. It passes the limits of offices and client
levels. It does not pass the National Bank, a special limit or the day limit of the
branch. It stays used when the payment is taken back.

**Blocks have three levels.** No new services, no money out, no access. A block is for the
clients of offices, all or one group, with a reason from a list, an end after 14 days at
most, a text for the clients and names that are left out. It does not touch the blocks of
others: a client who is blocked by the compliance office stays blocked.

**Who decides.** The nearest office above all the offices it is about; for a special
limit and the National Bank, head office. Nobody decides about an own request.

**In an emergency the second person comes afterwards.** Head office can start a block, or
stop a special limit, at once. A "no" turns it back. An urgent block without a yes
ends after 4 hours.

**The client hears what helps, not why.** The message has the text of the block, its end
and the number of head office. A block cannot be saved without this number. The
reason inside is only for staff.

**A standing instruction that a limit or a block stops is not tried again.** Too little
money can change in the night; a rule does not.

**A stopped payment is a line.** The refusal is written in its own transaction, because
the payment itself leaves nothing behind. Nobody can change or delete it.

**Not decided by this piece.** The amounts. Those of the start file are samples, and
those of the National Bank follow a directive of 2020. The compliance office must
confirm them before real money.
