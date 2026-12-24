# 5. Messages, codes and hooks (piece 1E)

- **The message program is a program of its own.** When it stops, no payment
  waits. The core saves a message in the transaction of the change it tells
  about; the message program collects it. The two talk through a door that the
  entry does not show (`platform/inside`), with a key from the Vault.
- **A code is the exception: the core waits for it**, because a person does. The
  code is never saved readable, in either database. A second SMS company gets a
  new code, and the first one stops working.
- **A code goes only to the registered phone**, never to a mailbox.
- **No message holds a link.** The form refuses one, so an institution can tell
  its clients that every message with a link is false.
- **A test from a screen always starts with TEST**, so nobody can use it to send
  a false message in the name of the institution.
- **An address that somebody types on a screen may not lead into our own
  network** (`platform/outside`), except to networks in `BINAS_REACHABLE`.
- **A hook sends the kind of event and the number of the record**, never names or
  amounts. Each hook has its own place in the list of events, so a system that
  is away gets everything later, in order, and holds up nobody else.
- **Quiet hours hold back only reminders and bulk notices.**
- **An older text is never changed**, so it can be shown what a client got.
