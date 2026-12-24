# 14. Import of old data (piece 1N)

- **First a trial, then a second person, then the work.** An uploaded file adds
  nothing. Every row goes through the same checks as a record that somebody
  types, inside a transaction that is undone. So a wrong row is known before
  anybody approves.
- **One request for one file.** The checker sees the number of rows, the errors
  and the sums. A file with amounts is a money action.
- **Good rows are added, wrong ones wait.** The result file holds each row with
  the reason. The rows with an error can be taken alone, corrected and uploaded.
- **Three numbers stand beside each other:** what the old system says (a person
  writes it), what the file says, and what is here. The last one is read from
  the books again after the import, not counted along the way.
- **Rows that belong together stand or fall together**, for example all lines of
  one entry. Rows of offices and accounts may use rows above them, so such a
  file is tried in one go and has at most 20,000 rows.
- **The work is cut into goes of about 0.15 seconds**, like the day end, so
  clients do not wait. A server that stops leaves nothing half done: a row and
  what it added are saved together, and the database refuses to add a row twice.
- **The same file is added once.** The database keeps its fingerprint.
- **Products come in as drafts.** Somebody tries each one on a sample account
  before it is active.
- **Rows are sealed** like other personal data and removed after 90 days. What
  became of the file stays.
- **An own small reader for Excel and CSV** (`backend/platform/sheet`). It reads
  row by row, never the whole file, and refuses a file that grows without end.
- **To take a result file out** needs the person who uploaded it or a role that
  may take data out. A file with more than 5,000 rows, also from a report, is
  told to everybody who sees who exported reports. The number is a setting.
