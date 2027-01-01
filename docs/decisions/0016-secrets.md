# 16. Secrets vault on a page (piece 1P)

- **Nobody reads a value on a screen.** The page shows names, dates, who and
  why. The core has no right to read the secrets of the message program, so an
  error in the core cannot show them either.
- **A typed value goes straight into the Vault, to a new place** with a random
  number. The core may only create there, not write over anything. The request
  that waits for the second person holds only the number of the place. The value
  is in no request, no record of the audit trail and no database.
- **The approved change only points to the new place.** So nothing changes in the
  Vault when a request is refused, and the way back is to point to the one
  before.
- **The one before is kept for a time**: not at all, 1 hour or 24 hours. "Not at
  all" means two minutes, because servers read a secret again after one minute.
  Within this time it can be used again with one request.
- **Values that nobody approved are removed** after 30 days, replaced ones after
  their time, by the background work.
- **Keys between the programs are made by the core.** No person knows them. They
  change every 90 days, and for one hour the old one is accepted too, so nothing
  stops. A person can ask for a new one earlier.
- **Encryption keys get a new version, never a new key.** Everything from before
  can still be opened. The change is written in the database first and then done
  by the background work, because a request that waits is tried and undone, and
  the Vault cannot undo. The new version works for new data only; old data is
  not written again.
- **Another system can never get these rights**, whatever its role says.
- **Who read a secret** is only in the record of the Vault itself, which the core
  must not open. The page says so and shows the changes from the audit trail.
