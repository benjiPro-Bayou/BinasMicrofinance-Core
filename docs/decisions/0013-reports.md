# 13. Reports (piece 1M)

- **An own program, `backend/report`.** A heavy report must not slow down
  payments. It has its own login to the database and nothing else: no keys, no
  door to the outside. The core asks it through the inside door.
- **A report is a query that an administrator writes.** A new report needs no
  release. A second person approves each new version, and old versions stay.
- **Four walls keep a query from doing harm.** The words of the query are
  checked against a list of allowed functions. It runs in a transaction that can
  only read. The login sees only the views in the schema `report`. It stops
  after 2 minutes, and only four run at once.
- **The database adds the offices, not the query.** The core writes down who
  asks, with a secret key that ends after 5 minutes. The views show only the
  offices that belong to that key. Without a key they show nothing.
- **A module offers its own views**, in its own migration `..._reports.sql`. So a
  module can change its tables and keep its view. Of personal data only the names of
  staff are in a view; what is sealed, such as a phone number, is in none.
- **The run is written down before the report starts.** A report that fails or is
  stopped is in the list too.
- **Files are made on the spot and not kept.** At most 20,000 rows.
- **One kind of chart: bars of the first number.** The table with every value
  stands below it.
- **A letter is a report with a text**, with the names of columns in brackets.
- **Dashboards are the reports marked "Stands on the first page".** They are run
  again at each visit and follow the offices of the reader.
