# 2. Keys, personal data and the audit trail (piece 1B)

**Database logins.** Nobody has a lasting password. The Vault makes a login that
ends after an hour, and a program takes a new one long before that. Tables
belong to a group without a login.

**Personal data** is sealed with AES-256-GCM before it reaches the database.
The data key is saved closed; the Vault opens it once at the start and it then
stays in memory. The seal holds the version of the key and is tied to the
field and the record, so a value moved elsewhere does not open. To find a phone
number, a second key makes a search value; the same value always gives the same
one. The search key is not changed by `new-key`: all values would have to be
calculated again first.

**When the Vault is away** (rule R33), money moves for another 15 minutes
(`BINAS_VAULT_GRACE`, 1 to 25), then it stops with the answer `money_stopped`.
Showing data goes on while a database login lasts, up to an hour.

**The audit trail** has one line for each changed record, with the values before
and after. The database refuses a change that has none. Lines are never updated.
Every minute the new lines are closed into a batch: a hash of its lines, the
hash of the batch before it and a signature from the Vault. Once a day (UTC):

- the finished day is copied to a storage that locks the file for years, and
  the copy is read back; it can be checked without the database;
- the chain, the signatures and the lines of the last two days are checked,
  and a thirtieth of all older batches, so each line at least once in 30 days;
- the newest copy is compared with the database, which finds a trail whose end
  was cut off;
- attempts that the database refused are read from the server's own log.

What it finds is saved in `platform.audit_check` and logged with an `alert`.

**What this does not stop:** somebody who controls the core program itself can
write false lines that are then signed. A change made with the rights of the
database administrator is found, not prevented. Lines younger than a minute are
not in a batch yet, and today's batches are not in a copy yet.

**How long records are kept.** At least 1827 days (five years) for changes, events
and audit lines. The database refuses a shorter setting. Compliance must confirm
the time for Ethiopia; a longer one is only a setting.

**Storage.** Any storage with an S3 interface and object lock. The copies for
dev and test use Versity S3 Gateway. The lock stops everybody who comes through
the S3 interface; somebody with the disk of that machine can still destroy
files, so in live it is an own machine with other administrators.
