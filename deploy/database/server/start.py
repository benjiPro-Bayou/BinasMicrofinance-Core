#!/opt/patroni/bin/python
"""Runs one server of the database and makes sure that two sites never both
take payments.

Within a site, Patroni and the three deciding servers settle who is in charge.
Between the sites a person decides (switch.py). Two dangers are left, and this
script stands against them:

- The site that was lost comes back and believes that it is still in charge.
- The connection between the sites was cut, a person started the second site,
  and the first one was running all the time.

Every change from one site to the other has a higher number. A server that
wants to start asks the other site first, and a running one asks every few
seconds. The one with the lower number stops.
"""
import os
import pathlib
import signal
import subprocess
import sys
import time

import yaml

import backup
import measure
import settings
from common import ALIVE, DATA, HERE, NAME, RUN, THERE, ask, leader, log, number, run, state

CONFIRMED = pathlib.Path(RUN, "confirmed")  # made by confirm.py
ALONE = 60 * int(os.environ.get("BINAS_ALONE_MINUTES", 10))


def own_settings():
    """What the deciding servers say about this site. None when they do not answer."""
    answer = run("patronictl", "show-config")
    return yaml.safe_load(answer.stdout) or {} if answer.returncode == 0 else None


def last_number():
    """The number that counted when this server last worked. The time of the same file says when that was."""
    try:
        return int(ALIVE.read_text())
    except (FileNotFoundError, ValueError):
        return 0


def other_site():
    """The leader of the other site and its number."""
    found = leader(THERE)
    return (found, number(ask(found["server"], "/config"))) if found else (None, 0)


def reason_to_wait():
    if not THERE or not os.path.exists(f"{DATA}/PG_VERSION"):
        return None
    mine = own_settings()
    if mine is None:
        return "deciders_away", "the deciding servers do not answer"
    if mine.get("standby_cluster"):
        # It follows the other site and never starts to take payments by itself. But
        # payments that only this server knows must not be overwritten.
        if last_number() < number(mine):
            return "server_missed_switch", "the other site was put in charge while this server was away; run switch.py join here"
        return None
    there, theirs = other_site()
    if there and there["role"] == "primary" and theirs > number(mine):
        return "other_site_in_charge", "the other site is in charge; bring this one back with switch.py join"
    if leader([server for server in HERE if server != NAME]):
        return None  # another server of this site leads
    if there and there["role"] == "primary" and theirs >= number(mine):
        return "other_site_in_charge", "the other site is in charge; bring this one back with switch.py join"
    if there:
        return None
    silent = time.time() - ALIVE.stat().st_mtime if ALIVE.exists() else 0
    if silent < ALONE or CONFIRMED.exists():
        return None
    return "site_waits", "this server was away and the other site does not answer; if the other site is not in charge, run confirm.py"


def overtaken(config):
    """True when this site believes to be in charge although the other one was put in charge."""
    if not THERE or config.get("standby_cluster"):
        return False
    there, theirs = other_site()
    return bool(there) and there["role"] == "primary" and theirs > number(config)


def leads():
    me = state(NAME)
    return bool(me) and me["role"] == "primary"


class Stopped(Exception):
    pass


def stop(*_):
    raise Stopped


def end(server):
    """Patroni stops the database in order and gives its place to the copy."""
    if server and server.poll() is None:
        server.send_signal(signal.SIGTERM)
        try:
            server.wait(60)
        except subprocess.TimeoutExpired:
            server.kill()


def main():
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    os.umask(0o077)
    server, said, saver = None, 0, backup.Saver()
    try:
        settings.take()
        while True:
            if server is None:
                if why := reason_to_wait():
                    if time.time() - said > 60:
                        said = time.time()
                        log(why[1], alert=why[0])
                    time.sleep(5)
                    settings.take()
                    continue
                server = subprocess.Popen(["patroni", f"{RUN}/patroni.yml"])
            time.sleep(5)
            if server.poll() is not None:
                log("Patroni ended", alert="database_ended", code=server.returncode)
                return 1  # the container ends with everything in it and starts again
            config = ask(NAME, "/config")
            if not config:
                continue  # it starts
            ALIVE.write_text(str(number(config)))
            if settings.take(config):
                log("new settings or certificates")
                server.send_signal(signal.SIGHUP)
                run("psql", "-U", "postgres", "-c", "SELECT pg_reload_conf()")
            if overtaken(config):
                log("the other site was put in charge: this server stops", alert="other_site_in_charge")
                # The copies see the same. The one in charge stops last, or a copy would take its place.
                until = time.time() + 20
                while leads() and time.time() < until and any(state(s) for s in HERE if s != NAME):
                    time.sleep(0.5)
                end(server)
                server = None
                continue
            measure.write()
            saver.look()
    except Stopped:
        log("stopping")
        return 0
    finally:
        saver.end()
        end(server)


if __name__ == "__main__":
    sys.exit(main())
