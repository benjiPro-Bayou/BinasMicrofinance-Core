# 49. Partners with files, and settings from test to live (seventh part of 3A)

**One payment, one file.** A partner that takes files gets a file for each payment, with one line of headings and one line of
values, over SFTP. The reference stands in its name, so a payment can never be in two files. Files with many payments would be
quicker, but then one bad line holds up all others, and "was this payment sent?" has no clear answer.

**The name comes last.** The file is written under another name and gets its own name in one step. Before that step the partner
surely did not get it, so a second partner may be tried. After it the payment counts as sent, whatever goes wrong. A file that
is there already is never replaced.

**The answer is a file too.** We wait for it as long as the settings say. After that the payment stays on hold, and the service
"payment status" looks for the answer again, as with every other partner.

**The server must be known.** We sign in only where the public key of the server is the one in the settings. There is no "trust
the first time", because nobody would be there to say yes. We sign in with a user and a password, or a user and our key, both
from the vault.

**Files of the day are fetched by a person.** The settings name the file of bills and the report of the partner, with the day in
the name. A button fetches the file of today, and from there it goes the way of an uploaded file: every line is tried, and a
second person approves it. A program that loads it alone at night would leave out the maker.

**Settings are copied as a file.** A version of the settings is saved as a file in the test system and read in the live one.
Ledger accounts go by their codes, because their keys differ. An account that is missing there is named. Passwords and keys were
never in the settings, so they are not in the file. Reading it only fills the form: the tests and the second person come as
always. A direct line from the test system to the live one was refused, because nothing in the test system may reach the live one.
