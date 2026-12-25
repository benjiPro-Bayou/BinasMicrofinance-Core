# 0027 Matching statements of banks and partners

Piece 2I, second part (feature 4.12, criterion A4.9).

**The module `matching` keeps both sides.** A line of a statement comes from a
file. A line of the books is a copy of a line of the ledger, taken over at every
day end and whenever somebody asks. The ledger does not know the module.

**An account at a bank belongs to a ledger account, a currency and offices.** Two
accounts never have the same entries, so a line of the ledger lies beside one
statement only. These four do not change later; a new account takes their place.

**The system matches only what fits without a doubt.** That is the same amount
with the same reference within ten days, or the same amount within three days
when one side has no reference. Spaces, dashes and small letters in a reference
do not count. When a line fits two others, a person decides. What a person undid,
the system leaves alone.

**By hand, both sides must have the same sum.** Up to 100 lines belong together
in one match. A match, undoing one, and an entry for a line that the books do not
have each need a second person.

**"Match what fits" needs no second person.** It does what the day end does by
itself, books nothing, and every match can be undone. The audit trail has one line
for each time, and each match says who made it.

**Every open line has an owner and a last day**, from the settings of its account.
A line that nobody can explain becomes a suspense item with the same owner and
last day, and a year does not end while it waits.

**The page explains the difference of the two balances.** What the open lines do
not explain is shown in red: a part of the statement is missing, or the balance
before the first day was different.
