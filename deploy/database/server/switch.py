#!/opt/patroni/bin/python
"""Changes which site takes the payments. A person runs it, never a program.

    switch.py show        what both sites are at this moment
    switch.py planned     on the site that takes over, for the practice: both sites run, nothing is lost
    switch.py emergency   on the site that takes over, when the other one is lost
    switch.py join        on every server of the site that was lost, when it is back: it follows the other one
    switch.py storage without <site> | all
                          the storage of a site is lost, or it is back

Run it in the container of a database server:
    docker exec -it database-3.binas.internal switch.py show
"""
import datetime
import shutil
import sys
import time

import yaml

from common import ALIVE, DATA, HERE, HOME, JOINED, NAME, SITE, THERE, ask, leader, left_out, number, place, run, state
from settings import follow, storage_sites

PATIENCE = 180  # seconds for each step


def say(text):
    print(f"{datetime.datetime.now():%H:%M:%S} {text}", flush=True)


def yes(question, word):
    if input(f'{question} Type "{word}": ').strip() != word:
        sys.exit("nothing was changed")


def until(what, ready):
    end = time.monotonic() + PATIENCE
    while time.monotonic() < end:
        if found := ready():
            return found
        time.sleep(1)
    raise TimeoutError(f"{what}: not within {PATIENCE} seconds")


def sites():
    """The leaders of this site and of the other one."""
    return leader(HERE), leader(THERE)


def show():
    for name, servers in (("this site", HERE), ("the other site", THERE)):
        print(name)
        for server in servers:
            s = state(server)
            if s:
                config = ask(server, "/config")
                print(f"  {server}: {s['role']}, place {s['place']}, change number {number(config)}, backups in {place(config)}"
                      + (f", no backups to {', '.join(left_out(config))}" if left_out(config) else ""))
            else:
                print(f"  {server}: does not answer")


def prepare_backups(here, folder, without):
    """The first thing that a server writes when it takes over must already go to the
    right folder. Without it, a later restore would not find the way past this change."""
    ask(here["server"], "/config", {"in_charge": {"backups": folder, "without_storage": without}})
    say("the servers of this site get the place of the backups")
    time.sleep(12)  # start.py looks every five seconds


def take_over(here, now):
    ask(here["server"], "/config", {"standby_cluster": None, "in_charge": {"number": now}})
    until("this site takes over", lambda: (s := leader(HERE)) and s["role"] == "primary" and s)


def planned():
    here, there = sites()
    if not here or here["role"] != "standby_leader":
        sys.exit("run this on the site that follows and will take over")
    if not there or there["role"] != "primary":
        sys.exit("the other site does not answer as the one in charge. Is it lost? Then it is an emergency.")
    if not here["streaming"]:
        sys.exit("this site is not connected to the other one at the moment")
    behind = there["place"] - here["place"]
    if behind > 64 * 1024 * 1024:
        sys.exit(f"this site is {behind // 1024 // 1024} MB behind; wait until it is near")
    theirs = ask(there["server"], "/config")
    before = number(theirs)
    yes(f"No payments are possible for about a minute. {SITE} takes over from now on.", SITE)
    prepare_backups(here, place(theirs), left_out(theirs))
    start = time.monotonic()
    say("the other site stops taking payments and follows this one")
    ask(there["server"], "/config", {"standby_cluster": follow(HERE), "in_charge": {"number": before + 1}})
    try:
        # A server that stops in order sends everything before it ends. After that, its place is the last one.
        last = until("the other site follows", lambda: (s := leader(THERE)) and s["role"] == "standby_leader" and s)
        until("everything has arrived here", lambda: (s := leader(HERE)) and s["place"] >= last["place"])
    except TimeoutError as problem:
        say(f"{problem}. The other site gets its place back.")
        ask((leader(THERE) or there)["server"], "/config", {"standby_cluster": None, "in_charge": {"number": before}})
        sys.exit("nothing was changed; both sites are as before")
    say("everything has arrived here; this site takes over")
    take_over(leader(HERE), before + 1)
    say(f"{SITE} takes payments, after {time.monotonic() - start:.0f} seconds. Now start the programs of this site, see the README.")


def emergency():
    here, there = sites()
    if not here or here["role"] != "standby_leader":
        sys.exit("run this on the site that follows and will take over")
    if there and there["role"] == "primary":
        sys.exit(f"{there['server']} answers and is in charge. If it must stop, use: switch.py planned")
    answer = run("psql", "-U", "postgres", "-AtXc",
                 "SELECT to_char(pg_last_xact_replay_timestamp(), 'YYYY-MM-DD HH24:MI:SS TZ') || ' (' || date_trunc('second', now() - pg_last_xact_replay_timestamp()) || ' ago)'")
    print("The other site does not answer from here. That can also be the connection between the sites.")
    print("Before you go on, somebody must be sure that nobody can use the other site: it is without power,")
    print("or its programs were stopped. It stops by itself when it sees this site in charge, but only then.")
    print(f"The last change that arrived here is of {answer.stdout.strip() or 'an unknown time'}. Later ones are missing here.")
    yes(f"{SITE} takes over now.", SITE)
    lost = [site for site in storage_sites() if site != SITE]
    now = number(ask(here["server"], "/config")) + 1
    prepare_backups(here, f"binas-{now}", lost)
    take_over(here, now)
    say(f"{SITE} takes payments. Now start the programs of this site, see the README.")
    if lost:
        say(f"backups start again in binas-{now}, and go only to {SITE} from now on. When the other storage is back: switch.py storage all")


def join():
    there = leader(THERE)
    if not there or there["role"] != "primary":
        sys.exit("the other site is not in charge")
    theirs = number(ask(there["server"], "/config"))
    if state(NAME):
        sys.exit("this server runs. Only a server that waits, because the other site was put in charge, can join.")
    try:
        mine = int(ALIVE.read_text())
    except FileNotFoundError:
        mine = 0
    if mine >= theirs:
        sys.exit("this server did not miss a change; it needs no join")
    kept = HOME / f"lost-{theirs}"
    print(f"The data of {NAME} may hold payments that never arrived at the other site.")
    print(f"They are kept in {kept}, to compare them, see the README. This server then gets a new copy.")
    size = int(run("du", "-sk", DATA).stdout.split()[0]) if (HOME / "data").exists() else 0
    if shutil.disk_usage(HOME).free < size * 1100:
        sys.exit("there is not enough free space for the old and the new data. Copy the data folder to another disk and remove it first.")
    yes("This server follows the other site from now on.", NAME)
    if (HOME / "data").exists():
        (HOME / "data").rename(kept)
    JOINED.write_text(str(theirs))
    ALIVE.write_text(str(theirs))
    # The deciding servers forget what they knew of this site before. The first
    # server that starts then writes that this site follows.
    answer = run("patronictl", "show-config")
    if answer.returncode == 0 and number(yaml.safe_load(answer.stdout)) < theirs:
        run("patronictl", "remove", f"binas-{SITE}", input=f"binas-{SITE}\nYes I am aware\n")
    say("this server starts within a few seconds and copies the database from the other site")


def storage(*what):
    here = leader(HERE)
    if not here:
        sys.exit("no server of this site leads")
    known = storage_sites()
    if what == ("all",):
        without = []
    elif len(what) == 2 and what[0] == "without" and what[1] in known:
        without = [what[1]]
    else:
        sys.exit(__doc__)
    ask(here["server"], "/config", {"in_charge": {"without_storage": without}})
    say(f"backups go to {', '.join(s for s in known if s not in without)} within a few seconds")


if __name__ == "__main__":
    commands = {"show": show, "planned": planned, "emergency": emergency, "join": join, "storage": storage}
    if len(sys.argv) < 2 or sys.argv[1] not in commands or (len(sys.argv) > 2 and sys.argv[1] != "storage"):
        sys.exit(__doc__)
    try:
        commands[sys.argv[1]](*sys.argv[2:])
    except TimeoutError as problem:
        sys.exit(f"{problem}. It may still go on; look with: switch.py show")
