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

## How it is checked

`testdata/known_*.py` works out results with exact fractions, day by day, and
shares nothing with the program: no code, no method and no language. The test
compares every cent. Some results are worked out by hand in the test itself.
These files are the "known results". **No accountant has looked at them yet.**
