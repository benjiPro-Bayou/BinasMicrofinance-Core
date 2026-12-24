"""Makes the settings of Patroni and pgBackRest from those of this machine."""
import json
import os

import yaml

from common import DATA, HERE, JOINED, NAME, RUN, SETTINGS, SITE, THERE, left_out, place, short

SLOT = "other_site"  # keeps what the other site has not read yet
HOLDER = {"cacert": f"{SETTINGS}/authority.pem", "cert": f"{RUN}/tls/server.pem", "key": f"{RUN}/tls/server.key"}


def follow(servers):
    """The part of the settings that makes a site follow another one."""
    return {"host": ",".join(servers), "port": 5432, "primary_slot_name": SLOT, "create_replica_methods": ["basebackup"]}


def patroni():
    certificate = {"sslmode": "verify-full", "sslrootcert": HOLDER["cacert"], "sslcert": HOLDER["cert"], "sslkey": HOLDER["key"]}
    memory = os.environ.get("BINAS_DATABASE_MEMORY", "256MB")
    dynamic = {
        "ttl": 30, "loop_wait": 10, "retry_timeout": 10,
        # A payment is confirmed when the copy on the same site has it too. When
        # there is no copy, work goes on alone and an alert goes out.
        "synchronous_mode": True,
        # The deciding servers may all be away for a moment without a stop.
        "failsafe_mode": True,
        "maximum_lag_on_failover": 1048576,
        "check_timeline": True,
        "slots": {SLOT: {"type": "physical"}} if THERE else {},
        "in_charge": {"number": int(os.environ.get("BINAS_SWITCH_NUMBER") or 1),
                      "backups": place(None),
                      "without_storage": os.environ.get("BINAS_WITHOUT_STORAGE", "").split()},
        "postgresql": {
            "use_pg_rewind": True,
            "use_slots": True,
            "parameters": {
                "max_connections": int(os.environ.get("BINAS_DATABASE_CONNECTIONS", 300)),
                "wal_level": "replica",
                "wal_log_hints": "on",
                "hot_standby": "on",
                "max_wal_senders": 10,
                "max_replication_slots": 10,
                "archive_timeout": "60s",
            },
        },
    }
    if JOINED.exists():
        dynamic["in_charge"]["number"] = int(JOINED.read_text())
    if JOINED.exists() or os.environ.get("BINAS_FOLLOWS_OTHER_SITE") == "yes":
        dynamic["standby_cluster"] = follow(THERE)
    first = {"dcs": dynamic, "initdb": [{"encoding": "UTF8"}, {"locale": "en_US.utf8"}, "data-checksums"]}
    if moment := os.environ.get("BINAS_RESTORE_TO"):
        first["method"] = "backup"
        first["backup"] = {
            "command": f"pgbackrest --stanza=binas --type=time --target='{moment}' --target-action=promote restore",
            "keep_existing_recovery_conf": True, "no_params": True}
    # There is no restore_command: a copy gets the changes only from the server in
    # charge, which keeps them for it. In the storage of the backups there may be
    # changes of a site that was lost and went on alone, and a lost storage must
    # not hold up a server that takes over.
    return {
        "scope": f"binas-{SITE}", "name": short(NAME),
        "restapi": {
            "listen": "0.0.0.0:8008", "connect_address": f"{NAME}:8008",
            "cafile": HOLDER["cacert"], "certfile": HOLDER["cert"], "keyfile": HOLDER["key"],
            # Everybody with our authority may ask; only a database server may change something.
            "verify_client": "optional", "allowlist": ["127.0.0.1", *HERE, *THERE]},
        "ctl": {"cacert": HOLDER["cacert"], "certfile": HOLDER["cert"], "keyfile": HOLDER["key"]},
        "etcd3": {"hosts": os.environ["BINAS_DECIDERS"].split(), "protocol": "https", **HOLDER},
        "bootstrap": first,
        "postgresql": {
            "listen": "0.0.0.0:5432", "connect_address": f"{NAME}:5432", "data_dir": DATA,
            "bin_dir": "/usr/lib/postgresql/19/bin", "use_unix_socket": True, "use_unix_socket_repl": False,
            "authentication": {"superuser": {"username": "postgres"},
                               "replication": {"username": "replicator", **certificate},
                               "rewind": {"username": "rewind", **certificate}},
            "parameters": {
                "unix_socket_directories": RUN,
                "shared_buffers": memory,
                "ssl": "on", "ssl_cert_file": HOLDER["cert"], "ssl_key_file": HOLDER["key"], "ssl_ca_file": HOLDER["cacert"],
                "password_encryption": "scram-sha-256",
                "archive_mode": "on",
                "archive_command": "pgbackrest --stanza=binas archive-push %p",
                # A copy tells what its reports still read. A report that is in the way of the
                # copy is stopped after half a minute.
                "hot_standby_feedback": "on", "max_standby_streaming_delay": "30s",
                # What the other site has not read is kept up to here. After that, it needs a new copy.
                "max_slot_wal_keep_size": os.environ.get("BINAS_KEEP_FOR_OTHER_SITE", "64GB"),
                # The log of refused attempts is part of the audit trail, see ../server-log.sql.
                "logging_collector": "on", "log_destination": "jsonlog", "log_directory": "log", "log_filename": "postgresql-%a.log",
                "log_truncate_on_rotation": "on", "log_rotation_age": "1d", "log_rotation_size": 0},
            "pg_hba": [
                "local all postgres peer",
                "hostssl replication replicator all cert map=servers",
                "hostssl all rewind all cert map=servers",
                "hostssl postgres monitor all cert map=servers",
                "hostssl all postgres,replicator,rewind,monitor all reject",
                # The logins that the Vault makes. Everything without encryption is refused.
                "hostssl all all all scram-sha-256"],
            "pg_ident": [f"servers {server} {user}" for server in HERE + THERE for user in ("replicator", "rewind")]
                        + [f"servers {m} monitor" for m in os.environ.get("BINAS_MONITORS", "").split()]},
    }


def storage_sites():
    with open(f"{SETTINGS}/backup.json") as f:
        return [s["site"] for s in json.load(f)["storages"]]


def pgbackrest(without, folder):
    """backup.json names the storages, on both sites, and the password that closes the backups."""
    with open(f"{SETTINGS}/backup.json") as f:
        given = json.load(f)
    lines = ["[global]", "compress-type=zst", "start-fast=y", f"process-max={os.environ.get('BINAS_BACKUP_PROCESSES', 2)}",
             "archive-async=y", "spool-path=/var/spool/pgbackrest", "lock-path=/tmp/pgbackrest", "log-level-console=warn", "log-level-file=off",
             "io-timeout=10"]
    for s in given["storages"]:
        if s["site"] in without:
            continue
        repo = f"repo{s['number']}"
        lines += [f"{repo}-type=s3", f"{repo}-s3-endpoint={s['endpoint']}", f"{repo}-s3-bucket=database-backup", f"{repo}-s3-region=us-east-1",
                  f"{repo}-s3-uri-style=path", f"{repo}-s3-key={s['access_key']}", f"{repo}-s3-key-secret={s['secret_key']}",
                  f"{repo}-storage-ca-file={SETTINGS}/authority.pem", f"{repo}-path=/{folder}",
                  f"{repo}-cipher-type=aes-256-cbc", f"{repo}-cipher-pass={given['password']}",
                  f"{repo}-retention-full={os.environ.get('BINAS_KEEP_FULL_BACKUPS', 5)}", f"{repo}-bundle=y", f"{repo}-block=y"]
    return "\n".join([*lines, "[binas]", f"pg1-path={DATA}", f"pg1-socket-path={RUN}", ""])


def write(file, content):
    """Writes only when something changed and says whether it did."""
    try:
        with open(file) as f:
            if f.read() == content:
                return False
    except FileNotFoundError:
        pass
    with open(file + ".new", "w", opener=lambda path, flags: os.open(path, flags, 0o600)) as f:
        f.write(content)
    os.replace(file + ".new", file)
    return True


def take(config=None):
    """Brings all settings and certificates up to date. True when something changed.
    config is what the deciding servers keep for this site, once they are asked."""
    os.makedirs(f"{RUN}/tls", mode=0o700, exist_ok=True)
    changed = False
    for name in ("server.key", "server.pem"):
        with open(f"{SETTINGS}/{name}") as f:
            changed |= write(f"{RUN}/tls/{name}", f.read())
    changed |= write(f"{RUN}/patroni.yml", yaml.safe_dump(patroni(), sort_keys=False, width=1000))
    without = left_out(config) if config else os.environ.get("BINAS_WITHOUT_STORAGE", "").split()
    write(f"{RUN}/pgbackrest.conf", pgbackrest(without, place(config)))  # read again at each call
    return changed
