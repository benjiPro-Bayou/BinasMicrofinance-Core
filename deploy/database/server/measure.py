"""Writes what the monitoring wants to know about the database, for the
node_exporter of the machine (deploy/live/watch.yaml)."""
import os

from common import HERE, NAME, THERE, leader, run, short

FILE = "/measured/database.prom"
# One line for each figure. A copy knows only some of them.
EVERYWHERE = """
SELECT 'connections', (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend')
UNION ALL SELECT 'connections_allowed', current_setting('max_connections')::bigint
UNION ALL SELECT 'size_bytes', (SELECT sum(pg_database_size(oid))::bigint FROM pg_database)
UNION ALL SELECT 'longest_transaction_seconds', coalesce((SELECT extract(epoch FROM max(now() - xact_start))::bigint FROM pg_stat_activity WHERE backend_type = 'client backend'), 0)
"""
IN_CHARGE = f"""
UNION ALL SELECT 'copies_here', (SELECT count(*) FROM pg_stat_replication WHERE state = 'streaming' AND application_name = ANY('{{{",".join(short(s) for s in HERE)}}}'))
UNION ALL SELECT 'archive_waiting', (SELECT count(*) FROM pg_ls_archive_statusdir() WHERE name LIKE '%.ready')
UNION ALL SELECT 'oldest_transaction', (SELECT max(age(datfrozenxid)) FROM pg_database)
"""
OTHER_SITE = """
UNION ALL SELECT 'other_site_connected', (SELECT count(*) FROM pg_replication_slots WHERE slot_name = 'other_site' AND active)
UNION ALL SELECT 'other_site_lag_seconds', coalesce((SELECT extract(epoch FROM max(r.replay_lag))::bigint FROM pg_stat_replication r JOIN pg_replication_slots s ON s.active_pid = r.pid WHERE slot_name = 'other_site'), 0)
"""


def write():
    me = leader([NAME])
    primary = bool(me) and me["role"] == "primary"
    answer = run("psql", "-U", "postgres", "-AtqXF", " ", "-c", EVERYWHERE + (IN_CHARGE if primary else "") + (OTHER_SITE if primary and THERE else ""))
    lines = [f"binas_database_in_charge {int(primary)}"]
    lines += [f"binas_database_{line}" for line in answer.stdout.splitlines() if line]
    with open(FILE + ".new", "w") as f:
        f.write("".join(line + "\n" for line in lines))
    os.chmod(FILE + ".new", 0o644)
    os.replace(FILE + ".new", FILE)
