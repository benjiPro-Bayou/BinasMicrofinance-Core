#!/opt/patroni/bin/python
"""A person says that the other site is not in charge, so this one may start."""
import pathlib

from common import RUN

if input('Is the other site switched off, or did it never take over? Type "yes": ') == "yes":
    pathlib.Path(RUN, "confirmed").touch()
    print("this server starts within a few seconds")
