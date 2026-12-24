# 18. Interest, fees and schedules (piece 2A)

- **One package that only calculates.** `core/internal/calculation` knows no
  database, product or office. Terms and dates come in, amounts go out. So the
  calculator, the application, the day end and a correction use the same lines
  of code and cannot disagree.
- **A cent is rounded once, from the exact value.** Interest is kept as balance
  times percent times days, a number without a division. Dividing first turns an
  exact 0.005 into 0.00499 and loses a cent. The currency decides whether the
  middle goes up or to the even cent.
- **The day end takes one step after the other, a correction takes all steps
  again.** Both are the function `stretch`. What is booked for a day is the
  difference between two rounded totals, so the days always add up to the
  posting. A payment that is entered late, with its real date, gives the same
  account as one that was entered on time.
- **A closed period is never changed.** `Correction` gives the difference
  between what was posted and what is right, and that is posted today.
- **Money counts from the end of its day.** A deposit earns on the day it comes,
  a withdrawal no longer on the day it goes. The last day of a deposit does not
  earn.
- **Days in a year**: 360, 365, the real length of each year (a period over New
  Year is divided), and months of 30 days (30E/360).
- **Each tax is a line of its own**, rounded by itself.
- **Closing a deposit early calculates it again from its first day** with the
  lower rate. If more was posted already, the difference is taken back, together
  with its tax. A part that is taken out is closed like a deposit of its own.
- **Money that can be used has one function**, `Money.Usable`. Every channel
  must ask it.

## Loans

- **The payment is found, not taken from a formula.** The textbook formula knows
  only equal months. Here the exact payment is searched until nothing is left on
  the last day, so holidays, real days, parts paid out later, a last large
  payment and steps all work the same way. The last installment takes the
  difference of the rounding.
- **An installment changes only for a reason the client knows**: a new rate, a new
  part paid out, extra money that makes installments smaller, or new terms.
  Paying a few days early or late changes the interest and the last payment, not
  the monthly amount.
- **The state of a loan is worked out from its whole life**: the terms and all
  events, from the first day. Nothing is carried in a field that could be wrong. A
  payment with an earlier date is one more event in its place, and the correction
  is the difference between two states.
- **Interest on a late or early payment is one of three rules**: never counted
  again, counted by days, or counted again at each installment. The product
  chooses.
- **Extra money** pays the next installments, makes the loan shorter, makes all
  installments smaller, waits, or goes back. The product sets the usual way and
  one payment can choose another one.
- **No penalty on a penalty.** A penalty counts on late principal, or on principal
  and agreed interest, never on fees, on penalties or on the interest that comes
  from being late. It has a highest total, and days of our own delay do not count.
- **New terms do not make a late loan good.** The late days from before stay for
  the risk group until enough installments were paid on time (rule R13).
- **The true cost of a loan** contains every fee the client must pay, tax too, and
  money that is held as security. Optional fees are shown apart. It is found
  with real dates, as the European Commission does it. Both the yearly
  rate and the effective rate are given; the rules of a country decide which
  one is printed.
- **Income of a bad loan stops** after a set number of late days. What was not
  paid until then is moved to suspended interest.
- **Expected loss** is each year's chance to fail times the part that is lost times
  what is left, in the value of today. The percentages are settings and need an
  adviser.

## Products, calculation rules and the calculator

- **One function turns a product into a contract**: `products.LoanContract`, with
  the product, its version (zero: the one that counts that day), the day whose rules
  count, and what this loan adds (`LoanAsk`). The calculator, the application (2D)
  and the loan (2E) call it and nothing else, so they cannot differ.
- **A loan keeps its whole contract** as a record (`calculation.Contract` as JSON,
  with `LoanFrom` beside it). A new version of a product, charge, tax or rule
  never reaches a loan that runs.
- **A calculation rule is a kind of setting**, like a charge
  (`products/rule.go`), with versions, a start date and a second person. A
  product either takes a rule or keeps its own simple settings.
- **A rule carries its known results.** At least three loans with the first payment,
  the last one and all interest, and a note where they come from. The server
  works them out again at every save and refuses to start a rule with a difference
  of one cent. The maker sees the difference when trying it.
- **The rounding belongs to the currency**, not to the rule, so two rules cannot
  round the same money in two ways.
- **A rate that is known to change counts from its day** in the plan, also in the
  test of a product.
- **How much a client can borrow**: a part of what is left after the expenses and
  the payments for other loans, as on the approved screen. A limit on the income
  and on the security can be added; the lowest one counts.

## How it is checked

`testdata/known_*.py` works out results with exact fractions, day by day, and
shares nothing with the program: no code, no method and no language. The test
compares every cent. Some results are worked out by hand in the test itself.
These files are the "known results". The examples that the European Commission
published for the true cost of a loan, and those of the ISDA for the real length of a year,
are in `rules_test.go`. **No accountant has looked at them yet.**

Interest that waits without interest on it, together with equal installments, has
no such second program. There the test checks that all installments are equal and
that nothing is left.

A loan that is late and has a highest penalty takes about 3 thousandths of a
second for a year of its life. The day end must not work out more loans than
have changed or are late.
