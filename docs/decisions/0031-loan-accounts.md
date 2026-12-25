# 0031 Loan accounts, payments and changes

Piece 2E, the second half. Applications are in 0022, the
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

## Payments

- A payment comes from a savings account of the borrower, of the group or of a
  guarantor who said yes. No limit and no block of new services stops it.
- It counts from the day that is written, up to 31 days back, but never from
  before the payout or the last change. Later days are worked out again.
- What a payment pays first, and what happens with more than is due, comes from
  the product.
- Taking a payment back books the opposite entry. Both stay in the list. The loan
  has exactly the balance from before, because it is worked out from its events.
- The day end takes payments by itself only when the client agreed to it.
- Relief from interest, fees and penalties is an event too, with a reason.

## Cash at the counter

- The cash goes straight into the loan, not through the savings of the client. So
  a client without savings can pay, and no charge, limit or block of an account
  is in the way.
- `loans.TakeCash` books the entry with the line of the drawer, and the counter
  moves the cash in the same transaction. The payment stands in `counter.payment`
  with the kind `loan`, and the loan is in the place of the account.
- Every branch takes payments for every loan. A loan of another branch is found
  only by its whole number, and only at an open drawer.
- The movement of the loan keeps the number of the receipt. With it, only the
  counter can take the payment back, because the cash must leave a drawer.
- A second person approves each payment, as with every deposit.

## Changes

- **New terms** are an event with the new number of payments, first day, rate and
  months without payments. They can be taken back while nothing came after them.
  A loan that was late stays late until three payments in a row came in time,
  when the product names no other number.
- **A new loan that pays older ones back** covers changing the loan, adding money
  and joining several loans. The old loans do not count in the checks of the new
  one, and are closed with its money when it is paid out. The new loan keeps the
  link and the late days. The old loans do not count as well paid.
- **No more income**: the loan stays, but its income counts only when it is paid.
- **Written off**: what the client owes goes to losses. It stays written down what
  the client still owes, and money that comes later is income from lost loans.
- **Sold**: the price comes in, the difference goes to losses.
- Writing off and selling cannot be taken back. A branch manager asks and a
  district manager says yes.
- The committee decides about a client who had a loan that was written off.

## Loans from another system

- A loan comes as it stands on that morning: principal, interest not due yet, the
  payments that are late, each with its day, and the payments to come. Its contract
  here is only the rest, with the rules of the product of that day. So the loan
  has exactly the balances of the file, and nobody has to type old payments.
- The opening balances of the ledger hold the principal of all clients in one sum.
  Each loan takes its part out of it. Interest, fees and penalties not paid yet
  are on their accounts already; the loan knows what is booked of it there.
- The comparison shows number, principal and costs: old system, file and loaded.

## The next loan

A loan that was paid back and was never more than 30 days late counts for the
next step of a product, when the product says so.

## Not chosen

- **Balances that each payment changes**, as other systems do. A payment that
  comes late or is taken back would need every later step again by hand.
- **One entry in the ledger for each loan and night**: some millions of lines a
  night that nobody reads.
