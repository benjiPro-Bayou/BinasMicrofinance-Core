# 24. Accounts, deposits and their interest (piece 2C)

**2C comes in four parts.** 1: savings accounts, payments between accounts, blocks,
charges and interest. 2: deposits with a term, notices, standing instructions and
payments that wait for signatures. 3: shares, and old accounts from files. 4: the
pages.

**A type says who, a product says how much.** An account type has the owners, the
signing rule, the ages and when money can be taken out. A savings product points
to a type and has the interest, the fees and the ledger accounts. So an institution
makes a new kind of account by itself, without a new release.

**The ledger keeps the balance.** The module `accounts` writes a movement for each
change, in the same step as the ledger entry, and has no balance of its own. The
ledger also refuses a payment that the account cannot bear: what is held, the
smallest balance and the overdraft are one number there.

**Savings follow the product of each day.** A new rate counts for open accounts from
its first day. A deposit with a term keeps what was agreed, see below.

**The night counts one day, and never rewrites an old one.** It adds one day to each
account. A payment with an earlier date, 31 days at most, marks the account, and
the next night counts again from the last posting. The difference is booked today,
with the old value date. So late payments bring the same interest, to the cent, as
payments in time. The interest that nobody has yet is booked in one sum for each
office and product.

**A block belongs to who made it.** A branch blocks for the client, the compliance
office for a court, a loan for its security, and the night for an account on which
it could not work. Each side ends only its own blocks. The order of a court can hold
more than there is.

**An account changes its status only by the rules.** Pending, active, dormant,
unclaimed, closed or withdrawn. "Blocked" is no status: it comes from open blocks,
so an account can be dormant and blocked.

**A child has an account before it is a client.** The guardian is the client and acts.
At the set age nobody takes money out until the child brings papers, becomes a
client and takes the account over.

**What cannot be paid waits.** A charge that finds no money is owed, and the night
tries again. An account that owes something cannot be closed.

**Taking back is a new entry.** It mirrors the wrong one with the same value date, so
the interest becomes right too. The smallest balance does not protect a mistake.

**The account goes where the client goes.** When a client moves to another branch, the
ledger books the balance from one office to the other.

**No cash yet.** Money comes from and goes to the account of the product for transfers
from outside. Cash needs a drawer (2F), which this module asks through `Cash`.
Limits (2D) and unusual payments (2K) look at each payment through `Checks`.

## Deposits with a term (second part)

**A deposit keeps its promise.** The rate, the term and the version of the product are
fixed when the money comes. Taxes, charges and the account type are those of the day.
The money arrives in one payment of exactly the agreed amount.

**At the end the client's wish counts.** The night of the last day pays out to a savings
account of the same client, renews the amount, or renews it with the interest. A renewal
is a new round with the terms and the chart of that day. When the wish cannot be
done, the money stays, earns nothing more and waits for the client, with a note.

**The last day may be a day off.** The product says what happens then: end on that day, pay on
the next working day, or pay on the next working day with interest until then.

**Leaving early costs interest, never the deposit.** The rate is the agreed one, or the
one of the chart for the days that were kept, less the penalty. Before a number of days there
is no interest at all. All days are counted again with that rate and the
difference to what was posted is booked, also when it is negative. The page shows both results,
at the end and today, before anybody says yes. Only the whole deposit can be taken early.
The payment of a deposit is not taken back; the deposit is closed early.

**Recurring deposits have parts.** Each has a due day. A missed one can cost a fee,
make the term longer, or lower the rate of the whole term after so many times.
They are paid out at the end and never renewed.

**A notice is a promise about an amount and a day.** A payment uses the oldest notices
that are ripe. When the payment is taken back, the notice comes back too.

**A payment can wait for signatures.** It names the kind, the amount and the target. When enough
people signed, the payment names the order, and must be exactly this one. An order is paid
once. A second person still checks the payment itself.

**A standing instruction pays once for each due day.** The due day is part of its key, so a night that
runs again pays nothing twice. With too little money it tries again on the next days, as
often as the client wants. The client hears of the first miss and of the last one by SMS, which
shows only the last four digits of the account number. The messages leave after the
night, so a slow SMS company never holds up the day end.

**A transfer costs the withdrawal fee only when the product says so.** Charges on a client
are taken from one of the accounts of the client.

## Shares and dividends (third part)

**Shares are paid from a savings account of the client, and money comes back there.** So
all rules of that account count, such as its signatures and blocks. Cash first goes into the account.

**The ledger keeps what was paid, the module `shares` keeps the number.** A share account is
a client account of the ledger under the equity account of the product. When shares come back
at another price than was paid, the difference goes to an own account, which a
product with market prices must name. The oldest shares go back first, and only
those whose lock in period is over. Who gives all shares back has no account any more.

**A second person checks before anything is booked.** So no shares wait for an approval in the ledger, and
the account "Shares waiting" of a product is optional.

**A dividend counts the days.** Each share counts for each day on which the client had it.
A dividend is an amount for one share or one amount for all together; then
the parts add up to it, to the cent. No day of a product is paid twice; the database refuses it.
Clients who are not active, and accounts that are too young, get nothing when the product says so,
and the page shows how many these are before anybody declares it.

**The night pays.** It works out all parts at once and books what the institution owes, with the tax,
in one entry for each office. Then it pays account by account. When an account cannot take the money,
that part waits as a debt until somebody chooses another account.

**A mistake is taken back only as the newest movement**, and not after a dividend counted it.

## Accounts of an old system (fourth part)

**The ledger is opened first.** The opening balances of an office hold the money of all its clients in
one sum on the control account. Each account that comes from a file takes its part out of this sum:
the entry debits the control account without a client and credits it for the client. So the ledger stays the
same, and what is left without a client is money that nobody got yet. The report "Client money and the
ledger" shows it for each office. Only when it is zero, the move is complete.

**The rules of today do not judge yesterday.** Age, level, least balance and the interest chart are not asked
again for an old account. What the system needs to go on must fit: the client, the product, the currency and
the signing rule.

**Interest earned before comes as an amount**, for the days until yesterday. It is paid with the next posting,
and begins to earn interest with the next compounding period. Days before the account came are never counted
here again, so no later payment can have a value day before it.

**An old deposit goes on in the middle of its term** with the rate that was agreed. When it ends early, the
interest brought along becomes less in proportion to the lower rate. Parts that were late before
bring no second fee.

**Old shares keep the days on which they were bought**, for the lock in period and for dividends.

## Reports

**Reports read views, never the tables.** A person sees the accounts of the own offices only. The reason of an
order that stops an account stays with the compliance office and is not in any view.
