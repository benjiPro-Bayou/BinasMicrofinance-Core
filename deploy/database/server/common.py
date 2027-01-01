"""Shared by the scripts of a database server."""
import datetime
import http.client
import json
import os
import pathlib
import ssl
import subprocess

HOME = pathlib.Path("/var/lib/postgresql")
DATA = str(HOME / "data")
ALIVE = HOME / "alive"  # written by start.py
JOINED = HOME / "joined"  # written by switch.py join: this server follows the other site, whatever the plan said
RUN = "/run/postgresql"
SETTINGS = "/run/settings"
NAME = os.environ["DATABASE_NAME"]  # for example database-1.binas.internal
SITE = os.environ["BINAS_SITE"]
HERE = os.environ["BINAS_DATABASES"].split()  # the servers of this site
THERE = os.environ.get("BINAS_OTHER_DATABASES", "").split()  # those of the other one


def short(server):
    """database-1.binas.internal is database-1 for Patroni."""
    return server.split(".")[0]


def log(text, alert=None, **more):
    """One line in the same form as the programs write."""
    line = {"time": datetime.datetime.now(datetime.timezone.utc).isoformat(), "level": "ERROR" if alert else "INFO",
            "msg": text, "program": "database", "server": NAME}
    if alert:
        line["alert"] = alert
    print(json.dumps(line | more), flush=True)


def ask(server, path, change=None):
    """Asks Patroni on a server, or gives it a change of the settings. None when it does not answer."""
    trust = ssl.create_default_context(cafile=f"{SETTINGS}/authority.pem")
    trust.load_cert_chain(f"{RUN}/tls/server.pem", f"{RUN}/tls/server.key")
    connection = http.client.HTTPSConnection(server, 8008, timeout=5, context=trust)
    try:
        if change is None:
            connection.request("GET", path)
        else:
            connection.request("PATCH", path, json.dumps(change), {"Content-Type": "application/json"})
        answer = connection.getresponse()
        content = json.loads(answer.read())
    except (OSError, ValueError, http.client.HTTPException):
        return None
    finally:
        connection.close()
    if change is not None and answer.status != 200:
        raise RuntimeError(f"{server} refused the change: {answer.status} {content}")
    return content


def state(server):
    """What a server is at this moment: its role, whether it runs, and how far it is."""
    found = ask(server, "/patroni")
    if not found:
        return None
    place = found.get("xlog", {})
    return {"server": server, "role": found.get("role"), "running": found.get("state") == "running", "timeline": found.get("timeline"),
            "streaming": found.get("replication_state") == "streaming",
            "place": place.get("location") or place.get("replayed_location") or 0}


def leader(servers):
    """The server that leads a site: "primary" takes payments, "standby_leader" follows the other site."""
    states = [s for s in map(state, servers) if s]
    for role in ("primary", "standby_leader"):
        for s in states:
            if s["role"] == role and s["running"]:
                return s
    return None


def number(settings):
    """Counts the changes from one site to the other. The higher number is right."""
    return int(((settings or {}).get("in_charge") or {}).get("number", 0))


def left_out(settings):
    """The sites whose storage gets no backups at the moment, because it is lost."""
    return ((settings or {}).get("in_charge") or {}).get("without_storage") or []


def place(settings):
    """The folder of the backups. After an emergency it is a new one, because the
    lost site may have written changes with the same names into the old one."""
    return ((settings or {}).get("in_charge") or {}).get("backups") or os.environ.get("BINAS_BACKUPS") or "binas"


def run(*command, **more):
    return subprocess.run(command, text=True, capture_output=True, **more)
