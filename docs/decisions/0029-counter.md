# 29. The counter (piece 2F, the second half)

**A payment at the counter is one change in four places.** The drawer, the account of
the client, the ledger and the receipt change in one transaction, or nothing does. The
module `counter` owns only the receipt. Cash goes through `cash.Pay`, and the account
through the same functions that the back office uses, so there is one set of rules.

**A receipt number exists only for money that moved.** It has the office, the day and a
running number of that office. A request that waits has no receipt. The number is given
in the transaction of the payment, and the database refuses a second one.

**Every payment has a second person, except small withdrawals.** The amount is set in the
office portal, for all or for one office, and a change of it is decided at head office.
It counts everything that one client took without a second person on that day, at
every counter together. 0 means that every withdrawal waits. Without an amount every
withdrawal waits too, and so does each withdrawal in another currency than the own.

**Small withdrawals are read afterwards.** Each office has a list for each day. Somebody
who is not on it confirms that they read it. A withdrawal that comes later makes
the list unread again. A list that nobody read stays marked.

**The teller compares, the program shows.** Photo, signature and ID are on the page
before the amount. The teller must say that they were compared. Digits that the teller
has no right for stay hidden here as well.

**A client of another branch is found by the whole account number only.** A teller
cannot look around in other branches by name. It needs an open drawer, and each look is
written in the audit trail. Withdrawals and transfers there have an own amount for one day.
Above it the client goes to the own branch.

**Only payments of today can be taken back, at the office that made them.** The reason and
a second person are needed, and the cash moves back through the drawer of the teller who asks.
Both receipts stay, and each names the other. What is older is
corrected in the back office, because its day is counted and closed.

**The money of a cheque waits.** It is in the account at once, but held until somebody
says that the bank has paid. When the cheque comes back, the hold, the money and the
interest go back, and the charge is taken if the institution has set one. Cheques go into savings
accounts only.

**The page follows the approval by itself.** After sending, the teller sees "Waiting" with
what to do with the cash. The receipt appears on the same page when the second
person has agreed. A supervisor never types a password on the computer of a teller.
