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
| `secret/partner-<institution>/<code>-test`, `…-live` | Access to a bank, switch or biller, one for tests and one for real payments |
| `secret/inside-<institution>/core-message` | The key with which the two programs know each other |

The message, the partner and the client program have the same keys and logins as the core,
with `message`, `partner` or `client` in
place of `core`. No program can open what belongs to another. The report
program has no keys, only a login that reads the views for reports, and
`secret/inside-<institution>/core-report`.

`policies/` says what a program may do. One institution never sees another.
After a change of these files run `institution.sh` again for every institution
of an existing copy.

## Scripts for dev, test and training

| Script | Does |
|---|---|
| `first-setup.sh <copy>` | Prepares a new Vault (called by `new-copy.sh`) |
| `institution.sh <copy> <institution> [core\|message\|report\|partner\|client]` | Keys, logins and access of one institution, for one program |
| `unseal.sh <copy>` | Opens the Vault after a restart |
| `look.sh <copy> <command>` | One command of the Vault, for example `look.sh dev policy list` |
| `backup.sh <copy> <file>`, `restore.sh <copy> <file>` | Backup of everything in it |

After a restart of the machine the Vault is closed. Running servers go on for
their time without it; a server that starts then waits until it is open.

## Live

Three Vaults at site 1 and one at site 2 that is filled from the backup when it
is needed. What is different from the copies for tests:

- Everything goes over encrypted connections with our own certificates.
- **Five people hold the key, three open the Vault.** Each part is closed with
  the PGP key of one person. No person has two parts, and no part is on a server.
- **Nobody is administrator.** The first access is taken back after the setup.
  Three people make a new one together when it is needed.
- The access of a program works only from its own machine, and lies in memory
  (`/run/binas`), so a stolen disk holds none.
- The records of the Vault go to the machine of the monitoring at once.

**Without the Vault or its backup and three of the five people, sealed personal
data is lost for good.**

### First setup

The scripts run on the computer of the administrators. It has the folder
`live` that `../live/plan.py` made, with `authority.pem` in it, and the folders
of the machines beside it: `export BINAS_HOME=<folder "machines">`. All five
people sit together, each with an own computer or security key.

1. Start the Vaults: `BINAS_PART=vault machine.sh /etc/binas up -d` on their three machines.
2. Each person makes a PGP key and gives the public part: `gpg --armor --export <person> > <person>.asc`.
3. `live.sh live init <folder with the five files>`. Give each person the own
   file from `live/parts`, on paper and on a USB stick for the safe, then delete the folder.
4. Three people open the Vault: `base64 -d <person>.part | gpg -d | unseal.sh live`.
   The second and third server join when the first is open, so the three do it twice.
5. `live.sh live prepare`.
6. The databases: `../database/institution.sh live/vault <institution>`, see the
   top of that file. Then `institution.sh live <institution> core`, and the same
   for `message`, `report`, `partner` and `client`. The Vault changes the first password at once.
7. The access of the storages, from `storage/given` of one of them (both have the
   same): `look.sh live kv put -mount=secret core-<institution>/audit-storage access_key=audit-copy secret_key=-`
   and `… core-<institution>/file-storage access_key=files secret_key=-` for photos and papers
8. `live.sh live operator <name>` for everybody who runs machines and for each
   of the five people. It shows a password once.
9. Copy `live/backup` to `/etc/binas/vault-backup/access` on the Vault machine
   of site 2, try `second-site.sh /etc/binas backup`, and delete it here.
10. `live.sh live end`. From now on nobody is administrator.

### Later

| When | Who | What |
|---|---|---|
| A machine with programs started again | an operator | `access.sh live <machine> <name> \| ssh <machine> 'sudo mkdir -p -m 700 /run/binas && sudo tar -xC /run/binas'` |
| A Vault started again | three of the five | step 4. Work goes on while two of the three servers are open |
| A new policy, a new institution, a secret by hand | three of the five | `live.sh live administrator start <name>`, each of the three `… administrator part <name> <number>`, then `… administrator take <name> <code>`. After the work: `live.sh live end` |
| Site 2 takes over | three of the five | `second-site.sh /etc/binas restore`, then step 4 with `BINAS_VAULT_SERVERS=https://vault-4.<domain>:8200` |
| One of the five leaves | three of the five | `look.sh live operator rekey …` with five new PGP keys. The old parts are worth nothing after that. Not tried yet |

The backup is taken every five minutes at site 2 and kept for 30 days. More
seldom would not do: a key that changed after the last backup is missing at site
2, and with it everything that was closed with the new key. It is closed with
the key of the Vault. It is not on the storage of the database backups. Try it
twice a year, in the practice of the change of site.

When all operators lost their passwords, three people alone cannot make a new
administrator: since Vault 2.0 that needs a sign in. Then write
`enable_unauthenticated_access = ["generate-root"]` into `server.hcl` of the
three servers, restart and open them, make the new administrator, and take the
line out again.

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
