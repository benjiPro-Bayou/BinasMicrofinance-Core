# 11. Products and rules (piece 1K)

- **One engine for 21 kinds of settings.** Each kind is a description of its
  fields in `core/internal/products/kinds.go` and `kinds_rules.go`. The same
  description checks what comes in, draws the form and writes the audit trail,
  so a new field is written down once. Rules between fields and the test on a
  sample account are functions in `rules.go`.
- **Four groups, four rights**: products; charges, taxes and rates; rules for
  late loans and collateral; code lists, data tables and surveys. They have
  their own addresses in the agreement, because a right belongs to an operation.
- **A version is never changed.** Each save makes a new one that counts from a
  chosen day. A loan or an account will keep the version it began with. A later
  plan takes the place of an earlier one that has not begun.
- **Draft, active, closed.** A draft may be incomplete and nobody can use it.
  What is active needs all its fields and accounts, so there is no accounting
  method "None".
- **Try before use.** The maker tries the terms on a sample account and sends
  the result along. The core works it out again and refuses another result. The
  second person sees the sample and the result.
- **Nothing breaks what uses it.** After each change, all active records that
  point to the changed one are checked again. So a range that would leave a gap
  in a bucket, or a charge that a product needs, cannot change or close. The
  same check protects ledger accounts.
- **The currency of a product stays** once it was active. So do the kind of
  record that a data table belongs to and the type of its columns.
- **A product gets its number for account numbers by itself**, and the number is
  never used again. With two digits there is room for 99 products; the format
  can give them more.
- **Columns of a data table have a hidden key**, so their names can change and
  the values of a column that was taken away stay.
- **Amounts travel as texts** and are kept as they were written. Nothing is ever
  made into a floating point number.
