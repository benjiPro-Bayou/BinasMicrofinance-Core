# 0031 Loan accounts and paying out

Piece 2E, the second half, first part. Applications are in 0022, the
calculation of loans in 0018.

## A loan is its contract and what happened to it

The contract that the client accepted is stored once and never changes. Next to
it stands a list of events. How the loan is on a day (what is due, late,
accrued, paid) is always worked out from the two. So something that comes late,
is taken back or was forgotten is only another list, and not a repair of sums.

The columns of `loans.account` (principal, late amount, late days, next payment)
are a copy for lists and limits, written by the day end and by each change. The
page of a loan works the state out again.

## What is booked

For each state there is a set of amounts by ledger account: principal,
receivables, income, taxes and money of the client. The loan keeps what is
booked of it. Each entry is the difference between the two sets. That makes
every way back exact, and a night that was left out is made good by the next.

- `accrual`: income is what was earned. `cash`: what was paid. `upfront`: all
  interest and fees of the plan from the first day.
- When a loan is later than the product allows, its income goes down to what
  was paid, and comes back when the client pays.
- Tax of an installment is booked when it is paid. Tax of a fee at the start is
  booked at once.
- The ledger account of the principal has a line for each loan. The others have
  one line for all loans of an office in one night.

## Paying out

- Only an accepted application is paid out, on its day or later, and before its
  first payment. The days of the payments stay, so a later payout costs less.
- All checks of the decision run once more, with today's lending limits and
  what is true of the clients, guarantors and securities now.
- Whoever asked for the yes cannot pay the loan out. A third person is needed.
- The money goes into a savings account of the client or of the group. A block
  of new services stops it.
- Fees at the start are fixed amounts from then on, as on the facts sheet.
- Of a group some members can be paid first. After that nobody can end the
  application or take the yes back.

## Parts

A product can allow parts. Each part after the first waits for a person who
writes down what was checked, with photos. No part goes out while something is
late. A part that does not come lowers the loan, and the payments are worked out
again. A loan with flat interest has no parts, because its interest is for the
whole amount from the first day.

## Giving a loan back

Within the days that the lending rules allow, the client gives back what came
into the account. All fees come back and there is no interest. It is refused
once something was paid.

## The next loan

A loan that was paid back and was never more than 30 days late counts for the
next step of a product, when the product says so.

## Not chosen

- **Balances that each payment changes**, as other systems do. A payment that
  comes late or is taken back would need every later step again by hand.
- **One entry in the ledger for each loan and night**: some millions of lines a
  night that nobody reads.
