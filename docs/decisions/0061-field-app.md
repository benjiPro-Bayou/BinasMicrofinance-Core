# 61. The field app (3L)

**It asks the core, through a door of its own.** Officers work with clients, groups and loans, and the rules for these are in the core.
A program in between would have to repeat them. So the core answers under `/field/` as well. Behind this door it knows only
what an officer does outside: no payments at the counter, no settings, no users, no books. The door has its own port at the firewall, and the
staff door and this one do not share sessions.

**A phone is let in by somebody at the office.** The key of the phone signs every sign in. The officer signs in with password and code, the
office compares a number with the phone in the hand, and then the PIN opens the app. An officer has one phone. A new one blocks the old one.

**Everything on the phone is encrypted, and the phone alone cannot open it.** The key of the data is made from the PIN and a key that the
core gives after password and code. The phone keeps it locked with the PIN and forgets it after 5 wrong tries. Six digits would not hold for
long against somebody who takes the memory out of the phone, so the second half of that protection is the safe of the phone itself. A blocked phone
erases its data when it next has a connection. Nobody can erase a phone that never connects again.

**An entry has its number from the moment it is written.** It is sent in order, one after another, and the same number again when no answer
came. The core does it once. A no stops only its own entry and what depends on it.

**Cash is counted twice.** What an officer took is no payment yet. It is kept at the core as cash in the hand of the officer, also when the entry does not
fit, because the cash is there. Handing over writes a collection sheet, and the teller books it after counting, as with paper. So
the ledger never has money that nobody has counted. The client gets a receipt with a number of this phone at once, and the SMS when the teller has counted.

**A correction needs a second person,** because the client has a receipt. An officer never takes an entry of money away alone.

**Two people change the same client.** The phone remembers what it saw. When the record is another one now, it joins what only one of them changed and
asks the officer about the rest. Phone number and email come from the core only in part, such as f•••@example.com. That is enough to see a change,
and it is never sent back.

**Money out needs a connection.** Without one nobody can see the balance, the limit or the yes of a second person. The officer pays it from the
cash in the hand, and the teller counts that much less.

Chosen without Sol, and a setting: 48 hours without a connection, at most ETB 50,000 in the hand, the PIN again after 5 minutes, the
password again after 30 days. The app does not follow where an officer is.
