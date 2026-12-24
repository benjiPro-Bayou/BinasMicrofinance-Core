# 17. Setup wizard (piece 1Q)

- **The wizard keeps no list of what is done.** What a step has and misses is
  read from the records each time. So it can be left and opened again whenever
  somebody likes, work that was done elsewhere counts, and something that goes
  missing later opens its step again.
- **Start values are samples until two people say that they are right.** An
  empty system begins with a file for its country: chart of accounts, roles,
  rules for passwords, currency. A wizard that only counts records would show
  all of this as done. So these steps ask a question, and the answer goes
  through maker and checker like any other change. The audit trail keeps who
  answered, and what there was at that moment.
- **The other steps have no button.** They are completed when nothing is
  missing: an office for clients, an employee, a fund, a product in use. A
  draft does not count.
- **What the wizard misses on purpose from the start file:** tax and pension
  rates and holidays. A wrong rate that looks finished is worse than none.
- **Two warnings that a list of records would not show:** codes by SMS are not
  possible without an SMS company, and a kind of change that fewer than two
  people can check stands still.
- **Exchange rules** are not needed with one currency. With more, the step says
  that it comes with currency exchange. It holds up no other step.
- **The module knows only the steps.** What each one looks at is in
  `core/internal/app/setup.go`, which may call all modules.
- **The home of the administration asks for no numbers of its own.** It uses the
  lists that exist, and only those that the roles of the person open.
