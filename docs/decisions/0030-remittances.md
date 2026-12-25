# 30. Money sent by name (piece 2F, the second half)

A client brings cash to one branch, and somebody without an account fetches it at another
one. The module `remittances` owns the state of it; cash goes through `cash.Pay` and the
money lies in the ledger account "Remittances to pay" until it is fetched or given back.

**Three things must agree before cash leaves the drawer:** the reference, the name on the
ID paper, and the number of the ID paper if the sender gave it. Names are compared word by
word, because papers here have two, three or four names: every word of the shorter name
must be in the longer one, and one word is never enough. The answer to a wrong try does
not say which of them is wrong, so nobody can guess step by step.

**The reference is 12 random digits, not a running number.** It is kept sealed. Only the
branch that took the money sees it whole, only until the money is paid, and each
look is in the audit trail. The paying teller sees the name of the receiver as first letters
and has to read it from the paper. Each search is in the trail, also one that found nothing.

**It is paid once.** The state goes from ready to paid or to returned and never back, and
the database refuses everything else. There is no way to take back a payout, because the
person with the cash has left.

**What waits is compared with the books every night.** Each remittance keeps the ledger
account where its money lies. Nobody books on that account by hand, and the day end stops
when the open remittances and the account differ in any office.

**The fee is earned when the money is sent.** It comes back only on the same day, when
the sending was a mistake. After the last day the receiver cannot fetch it any more, and
the sender gets the amount without the fee. It never becomes income of the institution.

**Names are compared with the watch lists before anything is paid.** One that is like a
listed name is held, and only head office lets it go, with a reason. The branch only hears
that head office looks at it, so nobody at the counter can warn the client.

**The sender needs an account.** So the institution knows who sends, and the
amount for one day counts for the person and not for a piece of paper. The page asks the
core what to collect, so the fee is calculated in one place only.
