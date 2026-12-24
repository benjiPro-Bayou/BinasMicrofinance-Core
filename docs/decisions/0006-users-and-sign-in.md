# 6. Users and sign in (piece 1F)

- **A password alone opens nothing.** After it comes a code with 6 digits, by SMS
  or from an authenticator app. The app is the choice of the user, unless a
  setting or an administrator asks for it.
- **A first or forgotten password is chosen with a code of 8 digits, never with a
  link.** A person can then learn one rule: a message with a link is false. The
  code works for 10 minutes when the user asked for it and 24 hours when an
  administrator sent it. Codes of 6 and 8 digits never replace each other.
- **The session is a secret in a cookie** that scripts cannot read and that other
  sites cannot use. The database keeps only its hash. Every request asks whether
  the session and the user still count, so an ended session stops at once.
- **Nobody learns whether a username exists**: the same answers, about the same
  time, and the same lock after five wrong tries.
- **An administrator never sees a password or a code**, cannot change the own
  access, and cannot reset the own password with a code alone. Two active
  administrators must always stay.
- **Passwords are kept with Argon2id and a second secret from the Vault**, so a
  stolen database alone is not enough to try passwords. The 10,000 most common
  passwords are refused with a list inside the program; no password is ever
  asked for at an outside service.
- **Live updates carry no content.** The core only tells an open page what to
  read again (`platform/live`, over PostgreSQL). A lost message does no harm.
- **Reading who is signed in does not keep a session alive**, but typing in a long
  form does.
- **The first two administrators are made on the server** with the command
  `add-administrator`. There is no built in user and no first password.
- **Until roles come (1G)**, a user is an administrator with every right or a user
  with none. Any other start would have been a half made role matrix. Replaced by
  decision 7.
