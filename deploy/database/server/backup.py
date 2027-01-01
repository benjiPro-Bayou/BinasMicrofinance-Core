"""Takes the backups of the server in charge, on the storages of both sites."""
import json
import os
import subprocess
import tempfile
import time

from common import NAME, log, run, state

HOURS = float(os.environ.get("BINAS_BACKUP_HOURS", 24))  # between two backups
FULL_DAYS = float(os.environ.get("BINAS_FULL_BACKUP_DAYS", 7))
MEASURED = "/measured/backup.prom"


def known():
    """The backups on each storage: number of the storage -> list of (end, kind). None for one
    that has not been prepared, and no entry for one that does not answer."""
    answer = run("pgbackrest", "--stanza=binas", "--output=json", "info")
    lists = {}
    for stanza in json.loads(answer.stdout or "[]"):
        for repo in stanza.get("repo", []):
            code = repo["status"]["code"]
            if code in (0, 2):  # ready, with or without a backup
                lists[repo["key"]] = [(b["timestamp"]["stop"], b["type"]) for b in stanza.get("backup", []) if b["database"]["repo-key"] == repo["key"]]
            elif code in (1, 3):
                lists[repo["key"]] = None
    return lists


class Saver:
    """Looks once a minute whether a backup is due. One runs at a time, beside the database."""

    def __init__(self):
        self.running, self.looked, self.rest = None, 0.0, {}

    def look(self):
        if self.running:
            command, process, words = self.running
            if process.poll() is None:
                return
            self.running = None
            with words:
                words.seek(0)
                error = words.read()[-1000:].decode(errors="replace")
            if process.returncode != 0:
                log("a backup failed", alert="backup_failed", storage=command, error=error)
                self.rest[command] = time.time() + 600
            else:
                log("backup done", storage=command)
            self.looked = 0
        if time.time() - self.looked < 60:
            return
        self.looked = time.time()
        me = state(NAME)
        if not me or me["role"] != "primary" or not me["running"]:
            self.measure({})
            return
        lists = known()
        if None in lists.values():
            # With the same lock, archiving can start at this moment, find it taken and then wait a minute
            # for nothing. The first backup waits for the archive and would fail.
            answer = run("pgbackrest", "--stanza=binas", "--lock-path=/tmp/pgbackrest-create", "stanza-create")
            if answer.returncode != 0:
                log("the storage for backups is not ready", alert="backup_failed", error=answer.stderr[-1000:])
            lists = {storage: backups for storage, backups in known().items() if backups is not None}
        self.measure(lists)
        for storage, backups in lists.items():
            if time.time() < self.rest.get(storage, 0):
                continue
            last = max((end for end, _ in backups), default=0)
            full = max((end for end, kind in backups if kind == "full"), default=0)
            if time.time() - last < HOURS * 3600:
                continue
            kind = "full" if time.time() - full > FULL_DAYS * 86400 else "incr"
            log("backup starts", storage=storage, kind=kind)
            words = tempfile.TemporaryFile()  # pgbackrest gives its reasons on both ways out
            self.running = storage, subprocess.Popen(
                ["nice", "pgbackrest", "--stanza=binas", f"--repo={storage}", f"--type={kind}", "backup"],
                stdout=words, stderr=subprocess.STDOUT), words
            return

    def measure(self, lists):
        """For the alert "no backup for too long". Only the server in charge says something."""
        lines = [f'binas_backup_last_seconds{{storage="{storage}"}} {max((end for end, _ in backups), default=0)}' for storage, backups in lists.items()]
        with open(MEASURED + ".new", "w") as f:
            f.write("".join(line + "\n" for line in lines))
        os.chmod(MEASURED + ".new", 0o644)
        os.replace(MEASURED + ".new", MEASURED)

    def end(self):
        if self.running and self.running[1].poll() is None:
            self.running[1].terminate()
