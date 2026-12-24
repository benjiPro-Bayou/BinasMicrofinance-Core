#!/opt/patroni/bin/python
"""Brings the database of a chosen minute back, beside the running one. Nobody
can reach it over the network; it is for looking, and for the monthly proof
that the backups are good. See deploy/live/restore.sh.

    restore.py "2027-01-31 14:05:00+03"
    restore.py newest
"""
import os
import pathlib
import subprocess
import sys

import settings
from common import DATA, RUN, log

if len(sys.argv) != 2:
    sys.exit(__doc__)
moment = sys.argv[1]
os.umask(0o077)
settings.take()
if not pathlib.Path(DATA, "PG_VERSION").exists():
    until = [] if moment == "newest" else ["--type=time", f"--target={moment}", "--target-action=promote"]
    # Nothing of this copy may ever go back into the backups.
    done = subprocess.run(["pgbackrest", "--stanza=binas", "--archive-mode=off", *until, "restore"])
    if done.returncode != 0:
        sys.exit("the restore failed")
    log("the files are back, the changes up to the chosen minute follow")
memory = os.environ.get("BINAS_DATABASE_MEMORY", "256MB")
os.execvp("postgres", ["postgres", "-D", DATA, "-c", "listen_addresses=", "-c", f"unix_socket_directories={RUN}", "-c", f"shared_buffers={memory}",
                       "-c", "archive_mode=off", "-c", "synchronous_standby_names=", "-c", "logging_collector=off", "-c", "log_destination=stderr"])
