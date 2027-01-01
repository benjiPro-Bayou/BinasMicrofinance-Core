# 12. Day end and jobs (piece 1L)

- **The order is part of the program**, in `core/internal/app/jobs.go`. The
  design had a button to add a step. A wrong order takes wrong interest and
  penalties, so only a release changes it. A screen shows the order.
- **Jobs know no money.** `core/internal/jobs` takes care of order, parts,
  going on after a stop, and listing what failed. Each step comes from the module that
  owns the records. A later stage fills an empty place with `Parts`, `Next` and
  `Do`.
- **Work, audit line and place are one transaction.** A part remembers the last
  record that it finished. A server that stops loses only what was not saved,
  and any other server goes on.
- **A go is short, not large.** The accounts of one go are held until it is
  saved, and a client who pays waits for that. A thousand accounts at once made
  payments wait 5 seconds and some were refused. So a go grows or shrinks to take
  about 0.15 seconds, up to 1,000 records.
- **One bad record is listed and the others go on.** More than 100 in one part
  is no matter of single accounts, and the part fails.
- **A part is tried three times.** Then the administrators get an alert, and
  somebody asks to run it again. That needs a second person like every other
  change. Automatic work needs none.
- **The night begins at 00:30** in the time zone of the head office and can move
  between 00:00 and 05:59. Missed nights follow one after the other by
  themselves; no day is left out.
- **The day end cannot be switched off.** Starting it by hand needs a second
  person. In a live copy it is refused while the day is not over.
- **The business date moves alone.** The last step waits until every change of
  the old date is saved, and new ones wait for the new date.
- **Making room and removing old records** is a job of its own, at 04:00.
