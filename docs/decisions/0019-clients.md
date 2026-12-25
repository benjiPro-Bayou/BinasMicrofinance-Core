# 19. Clients, papers and watch lists (piece 2B)

**One record for everybody.** Persons, companies, groups and centers are rows of
one table with a number, an office and a status. Accounts and limits later belong
to a client, whatever kind it is.

**A client begins as a request.** The form with its papers waits for the checker
like every other change. After the approval the client is "pending" until the
check with the watch lists is done, a few seconds later, and only then "active".
A form that somebody began can be kept and continued; it is sealed, and only that
person sees it.

**Branch staff never see that a name was like one on a list.** Telling a client
that is not allowed in many countries. They see "pending"; the history says
"Check by the compliance office". Only the compliance office sees the reason.

**The same paper means the same person.** A number of a paper that somebody else
has is refused. The same phone, or the same day of birth with a name that sounds
alike, is shown first; who still wants to go on must say about each one that it
is somebody else, and that stays in the trail.

**Levels.** Level 1 needs a phone, level 2 a paper that proves the identity,
level 3 the address and the work too. The rules can be changed. An ended paper
does not lower the level: it puts the client on the list "Papers to renew", and
the regular check cannot be finished without the new one. Whether money is held
back then is decided with the limits (2D) and with compliance (2K).

**Risk is points.** Each reason has points that the compliance office sets, and
the sum gives low, medium or high with the time until the next check. A person
can set it by hand, with a reason. After new rules all clients are counted again
in the background.

**Names are compared in the memory of the program, not in the database.** Asking
the database about each name took ten hours for ten million clients. The list is
small, the clients are many: so the program loads the list, and compares each
client with the same rule that the database uses for one name. A test keeps both
equal.

**A decision about a name stays.** "Not the same person" counts until the entry of
the list or the name of the client changes. A new note alone does not ask again.
When it was wrong, two people of the compliance office can decide again.

**An active client who is on a list gets a high risk at once.** Nobody is rejected
who has accounts already, because the money must be dealt with first. The branch
sees only the risk. What is blocked comes with the limits (2D) and compliance (2K).

**Search by whole words is one index over both names** (Latin letters and the
own letters of the client). Phone and paper numbers are sealed; a keyed print of
them finds a whole number, never a part of one.

**Photos and papers lie at both sites.** The program saves a file in the storage
beside it, and the work in the background brings it to the other site within
seconds. When one storage is lost, reading and saving go on with the other one.
We do this ourselves, because then the database knows of each file whether it has
a second copy. A file is sealed before it leaves the program, and older versions
stay for 30 days, so that a stolen access cannot destroy papers.

**Names of offices are no secret inside the institution.** A client can be moved
to an office that the maker cannot see; for that the maker finds its name.

**Old numbers come only with the import.** A form cannot set them.

All amounts, points and lists of words are samples until the compliance office
of the institution confirms them.
