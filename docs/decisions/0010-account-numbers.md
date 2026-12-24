# 10. Account numbers (piece 1J)

- **Starting format of an account: 13 digits.** Office 4, product 2, running
  number 6, check digit 1 (Luhn). Clients have 9 digits, receipts 15: office,
  date and a number that starts again each day. All of it is a setting.
- **A format is never changed.** A new one follows it from a chosen day and
  counts for new numbers only. A later plan takes the place of an earlier one
  that has not begun.
- **A number is never given twice**, whatever the kind of account, also after
  the account is closed. The database keeps this, not only the program.
- **Each office has an own code inside the numbers**, given by the system when
  the office is made. It is not the short code that people use, such as BLE,
  because that one has letters and can change. An office can have several, for
  example the codes of an old system.
- **When all numbers of an office are used, it gets its next code by itself.**
  Opening accounts does not stop.
- **The number of an old system stays with the account** and finds it, however
  people write it (spaces, dashes, small letters). A new number steps over an old
  one that looks the same.
- **A number of a client may look like the number of an account.** A search shows
  both.
- **Receipts are not in the list of given numbers**, because there are millions
  each month. Their running number starts again only with a new day, so they
  cannot meet either.
