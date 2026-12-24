# The Vault

The Vault holds every secret of the system. A program has only its own access
to the Vault, in two files (`vault_role`, `vault_secret`).

| In the Vault | For |
|---|---|
| `transit/keys/core-<institution>-data` | Opens and closes the data keys of personal data |
| `transit/keys/core-<institution>-audit` | Signs the audit trail; cannot be taken out |
| `database/roles/core-<institution>-app`, `-owner` | Makes database logins that end after an hour |
| `secret/core-<institution>/…` | Access to other systems, such as the storage |
| `secret/message-<institution>/…` | Access to the SMS companies and the mail server, keys of hooks |
| `secret/inside-<institution>/core-message` | The key with which the two programs know each other |

The message program has the same keys and logins as the core, with `message` in
place of `core`. Neither program can open what belongs to the other. The report
program has no keys, only a login that reads the views for reports, and
`secret/inside-<institution>/core-report`.

`policies/` says what a program may do. One institution never sees another.
After a change of these files run `institution.sh` again for every institution
of an existing copy.

## Scripts for dev, test and training

| Script | Does |
|---|---|
| `first-setup.sh <copy>` | Prepares a new Vault (called by `new-copy.sh`) |
| `institution.sh <copy> <institution> [core\|message\|report]` | Keys, logins and access of one institution, for one program |
| `unseal.sh <copy>` | Opens the Vault after a restart |
| `backup.sh <copy> <file>`, `restore.sh <copy> <file>` | Backup of everything in it |

After a restart of the machine the Vault is closed. Running servers go on for
their time without it; a server that starts then waits until it is open.

## Live

Piece 1P sets this up, with the same policies and `institution.sh` as the model.
What must be different from the scripts above:

1. Three Vaults, on different machines, reached with certificates. The program
   refuses a live Vault without `https`.
2. The key that opens the Vault is made in five parts with three needed
   (`vault operator init -key-shares=5 -key-threshold=3 -pgp-keys=…`). Each part
   goes, encrypted, to one person, who keeps it offline in a safe place. No
   person has two parts, and no part is on a server.
3. The access of the first administrator is taken back after the setup
   (`vault token revoke -self`). For later work three people make a new one
   together (`vault operator generate-root`).
4. `vault_secret` of a server works only from the address of that server
   (`secret_id_bound_cidrs`) and lies in memory (`/run`), not on a disk.
5. The records of the Vault itself (`vault audit`) go to another machine.
6. A backup every day, kept away from the database backups, and a restore that
   is tried twice a year. **Without the Vault or its backup and three of the
   five people, sealed personal data is lost for good.**

## Changing a secret

- Database passwords change by themselves, several times a day.
- Everything else changes in the Office portal, Administration > Security >
  Secrets vault, with a second person: keys of the SMS companies, access to the
  mail server and the file storage, keys of hooks, and new versions of the
  encryption keys. Nobody writes these values in the Vault by hand. The value
  goes to a new place, `<place>/<number>`, and the page says which one counts.
  See `docs/decisions/0016-secrets.md`.
- The keys between the programs change by themselves every 90 days, and at once
  on the same page.
- When the portal does not work: `core new-key --institution <code>` makes a new
  data key. Old data still opens.
- Access of a program: run `institution.sh` again, restart its servers one at a
  time, then destroy the old one (`vault write auth/approle/role/<name>/secret-id/destroy`).
