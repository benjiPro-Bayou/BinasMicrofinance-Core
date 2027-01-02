# The live system

Two sites. Site 1 works, site 2 follows and can take over. Everything here was
proven only in containers on one computer (`tests/end-to-end/live`), never on
real servers.

| Machine | Site 1 | Site 2 |
|---|---|---|
| Programs: entry, core, worker, messages, reports, screens | 2 | 1 or 2, switched off until the site takes over |
| Database | 2, one in charge and its copy | 1 that follows |
| Deciders: which database is in charge | 3, two beside the databases | 1 |
| Vault | 3 | 1, filled from the backup |
| Monitoring | 1 | 1, each watches the other |
| Storage: backups, copies of the audit trail, photos and papers | 1 | 1 |

What happens when something is lost:

| Lost | What happens | Payments lost |
|---|---|---|
| One machine with programs | The entry of the other one goes on. Staff need both addresses, see "The address for the staff" | none |
| The database in charge | The copy takes over by itself, about half a minute | none |
| One decider, one Vault, one storage | Work goes on, an alert goes out | none |
| Site 1 | A person starts site 2, see "Site 1 is lost" | those of the last seconds that had not arrived |

`plan.py` makes the settings of every machine from one file: `env`, the names,
the firewall, the list of certificates and the settings of each part. Look at
`plan.example.toml`. The real plan has no secret in it, but it stays out of the
repository.

## Setup

**1. Every machine** (Debian 13 or Ubuntu 24.04, Docker, nothing else):

- The disk is encrypted, swap is off (`swapoff -a`, and no line in `/etc/fstab`).
- `/etc/docker/daemon.json`: `{"live-restore": true, "log-driver": "json-file", "log-opts": {"max-size": "50m", "max-file": "5"}}`.
- The folder `deploy` of this repository at the released version, in `/opt/binas`.
- SSH with keys only, from the network of the administrators.
- The clock, see below.

**2. The plan**, on the computer of the administrators:

    deploy/live/plan.py plan.toml machines

Copy `machines/<machine>` to `/etc/binas` on each machine, owner root, mode 700.
`machines/live` stays on the computer of the administrators. On each machine:

    cat /etc/binas/names >> /etc/hosts
    cp /etc/binas/firewall.nft /etc/nftables.conf && systemctl enable --now nftables

**3. Certificates.** The authority is made once, on a computer without a network.
Its key and its password never touch a server.

    certificate.sh authority /media/authority            # once, without a network
    certificate.sh request /etc/binas                    # on each machine
    certificate.sh sign /media/authority <requests>      # without a network; read the names it shows
    certificate.sh use /etc/binas <requests>             # on each machine

Copy `authority.pem` also into `machines/live`. The entry has a certificate too.
Either the computers of the staff trust our authority, or put a public
certificate into `/etc/binas/entry/both.pem` (certificate, then key).

**4. Storages**, on both storage machines: write `ROOT_ACCESS_KEY` and
`ROOT_SECRET_KEY` (long random texts) into `/etc/binas/storage/env`, then
`machine.sh /etc/binas up -d`. Run `storage.sh /etc/binas` on the first one, copy
its files `storage/given/audit` and `storage/given/files` to the same place on the
second one, and run it there too: one access opens both, also after a change of
the site. After a new institution, run it again on both. Join the two files
`storage/given/backup.json` into one for all machines with a database:

    {"storages": [<file of storage 1>, <file of storage 2>], "password": "<openssl rand -hex 32>"}

It goes to `/etc/binas/database/backup.json`. **Keep it also in the safe of the
institution: without this password no backup opens.**

**5. Deciders and databases.** `BINAS_PART=decider machine.sh /etc/binas up -d` on
all of them, then `BINAS_PART=database …`, site 1 first. Look with
`docker exec database-1.<domain> patronictl list`: one leader, one "Sync
Standby", and on site 2 a "Standby Leader".

**6. Vault and institution:** [../vault/README.md](../vault/README.md), "Live".

**7. Programs** on site 1. First the access to the Vault (`access.sh`, also in
that file), then:

    machine.sh /etc/binas run --rm owner migrate            # BINAS_PART=programs for all of these
    machine.sh /etc/binas run --rm -T owner install --institution <code> --name "<name>" --business-date <date> < ../start/ethiopia.json
    machine.sh /etc/binas run --rm worker make-storage --institution <code>
    machine.sh /etc/binas run --rm message-owner migrate
    machine.sh /etc/binas run --rm message-owner install --institution <code>
    machine.sh /etc/binas run --rm partner-owner migrate
    machine.sh /etc/binas run --rm partner-owner install --institution <code>
    machine.sh /etc/binas run --rm client-owner migrate
    machine.sh /etc/binas run --rm client-owner install --institution <code>
    machine.sh /etc/binas up -d
    machine.sh /etc/binas run --rm worker add-administrator …     # two people

**8. Monitoring:** `BINAS_PART=monitor …` on its two machines, `BINAS_PART=watch …`
on all. When mail needs a password: `/etc/binas/monitor/mail_password`. Then try
an alert: stop the copy of the database for three minutes. People must hear it.

**9. Clock tables** (`crontab -e` as root):

    15 3 * * *  /opt/binas/deploy/live/storage.sh /etc/binas clean          # storage machines
    */5 * * * * /opt/binas/deploy/vault/second-site.sh /etc/binas backup    # Vault machine of site 2

**10. A practice switch and a restore, before the first real payment.**

## Firewall

`firewall.nft` refuses everything that the plan does not name, in both
directions, and writes refusals to the log of the machine. Staff reach only port
443 of the entries. The database is reached only by the programs and the Vault
of its own site and by the other databases. Only the message program (user
65533) and the partner program (user 65531) reach companies outside. Partners
answer on the ports of `partner_ports` in the plan. Partners that ask us come
from `partner_networks` to port 8440 of the entry, where they reach `/partner/` and nothing else.
The app of the clients comes from `client_networks` to port 8441, where it reaches
`/app/` and nothing else; the router in front sends port 443 of the name in
`client_hosts` there. The app of the loan officers comes in the same way from
`field_networks` to port 8442, with the name in `field_hosts`, and reaches
`/field/` and nothing else. An empty list keeps an app closed. After a change of
the plan: run `plan.py` again, copy the file, `nft -c -f` to try it, `nft -f` to use it.

All containers use the network of their machine, so this firewall sees the real
sender. Docker opens no ports of its own.

## Network between the sites, and for people

The two sites and the administrators are joined by WireGuard, on the routers or
on an own small machine at each site. The connection between programs is
encrypted once more by our certificates, so whoever holds the line sees nothing.

    # /etc/wireguard/wg0.conf of site 1; site 2 is the mirror image
    [Interface]
    PrivateKey = <wg genkey, made here, never leaves this machine>
    Address = 10.255.0.1/30
    ListenPort = 51820
    [Peer]                              # site 2
    PublicKey = <wg pubkey of site 2>
    PresharedKey = <wg genpsk>
    Endpoint = <public address of site 2>:51820
    AllowedIPs = 10.255.0.2/32, 10.2.0.0/16
    PersistentKeepalive = 25
    [Peer]                              # each administrator has an own key and address
    PublicKey = <key of the person>
    AllowedIPs = 10.1.9.2/32

Use two lines from two companies between the sites when you can. When somebody
leaves, remove the peer at once. Branches come in over their own lines or a VPN
of the staff; `staff_networks` in the plan names them.

## Exact clock

Codes of the sign in, certificates and the audit trail need the right time.
Every machine runs chrony and asks two clock machines of ours (`clock_servers`
in the plan). Only those ask outside.

    # /etc/chrony/chrony.conf on each machine
    server 10.1.0.2 iburst
    server 10.2.0.2 iburst
    makestep 1 3
    rtcsync
    # on the two clock machines instead: four sources, better with encryption (nts), and
    allow 10.0.0.0/8

An alert comes when a clock is half a second wrong or not set for ten minutes.

## The address for the staff

`hosts` in the plan is one name, for example `core.example.et`. It points to the
entries of the site that works. Give the name both addresses with a life of 60
seconds; a browser tries the second one when the first does not answer. When the
site changes, somebody changes the name to the other site.

## Work of every year

Certificates end after 397 days; an alert comes 30 days before. Repeat step 3
without `authority`, one machine at a time. The databases take the new ones by
themselves; restart the other parts of the machine.

## A new release

`../release/release.sh` works on one machine only and does not know the live
machines yet. In live, by hand: `migrate` once, then on one machine change the
release in `/etc/binas/env`, `machine.sh /etc/binas up -d`, look at the
monitoring for 15 minutes, then the other machine. To go back, write the old
number again. Changes of the database always work with the release before.

For a new image of the database: first the copy, then
`patronictl switchover`, then the other one.

---

# When something happens

`switch.py` runs in a container of a database, for example
`docker exec -it database-3.<domain> switch.py show`. It shows both sites.

## Practice: site 2 takes over (twice a year)

Allowed are 4 hours and 5 minutes of data. In the test it takes minutes and
loses nothing, but real people, real data and real lines need more time.

1. Tell everybody. Stop the programs of site 1: `BINAS_PART=programs machine.sh /etc/binas stop`.
2. On site 2: `docker exec -it database-3.<domain> switch.py planned`. It refuses
   when site 2 is behind. If something goes wrong, site 1 gets its place back.
3. On the Vault machine of site 2: `second-site.sh /etc/binas restore`. Three of
   the five people open it.
4. Give the machines with programs their access (`access.sh`) and start them. The
   first time also `run --rm worker make-storage --institution <code>`: the copies
   of the audit trail now go to site 1.
5. Change the address for the staff. Sign in, make a small payment, look at it.
6. Back again: the same steps with the sites changed. The Vault of site 1 was
   never away, so step 3 falls away. **Change no secret while site 2 works**, or
   it is missing after the way back.

Write down the times and what went wrong.

## Site 1 is lost

First find out if it is lost or if only the line is cut. **While site 1 may
still work for its branches, do not start site 2**, or payments are made on two
sides. Somebody must see that site 1 is off, or that its programs are stopped.

Then the same steps, with `switch.py emergency` in step 2. It says from when the
last change is that arrived. Payments after that are missing. The branches have
receipts of them. The backups start again in a new folder, with a full one. The
old folder still has everything from before; delete it after a year.

A site that comes back sees that the other one is in charge and stops by itself.
It never takes payments again until a person says so.

## A lost site comes back

On each database server of that site, first the one that was in charge:
`switch.py join`. It keeps the old data in a folder `lost-<number>`, because it
may hold payments that never arrived. It needs free space for a second
database. Compare the two, book what is missing with the receipts, and only then
delete the folder. After that `switch.py storage all` on the site in charge, and
when there is time, the way back as in the practice.

## A database server does not start and says "site_waits"

It was away for more than ten minutes and cannot ask the other site. If you are
sure that the other site is not in charge: `docker exec -it … confirm.py`.

## A storage is lost

Its changes wait on the disk of the database, and the disk fills. When it does
not come back within hours: `switch.py storage without <site>`. When it is back:
`switch.py storage all`.

**Photos and papers** lie at both sites. While one storage is away, new ones go to
the other and everybody can still see all of them; an alert says that the second
copy is missing. When an empty storage stands in the place of a lost one: steps 4
and 7 of the setup (`storage.sh`, `make-storage`), then

    machine.sh /etc/binas run --rm worker copy-files --institution <code>

The work in the background then copies everything back. When a whole site is lost,
photos and papers of its last minutes can be missing at the other one. The page of
the client then says that the file is not there; take it again.

## Something was deleted by mistake

Most mistakes are undone in the portal. To look at the database of an earlier
minute, beside the running one:

    restore.sh /etc/binas "2027-01-31 14:05:00+03"

Do this once a month in any case: a backup that nobody tried is none.

To put **the whole system** back to a minute, everything after it is lost. Stop
the programs, then all databases of both sites with `down -v`, and empty the
deciders of both sites (`BINAS_PART=decider … down -v`, then `up -d`). Add to
`/etc/binas/env` of the first server of site 1 `BINAS_RESTORE_TO="<minute>"` and
`BINAS_SWITCH_NUMBER="<higher than switch.py show said>"`, and when
`switch.py show` said another folder than `binas`, `BINAS_BACKUPS="<folder>"`. Start it, wait until
it leads, take the two lines out again and start the others. Site 2
copies everything again.

## The Vault is closed

After a restart of its machine. Three of the five people: see
[../vault/README.md](../vault/README.md). Running programs go on for 15 minutes
with money and for the rest of the hour without, then they stop.
