# 21. Collateral, surveys and reports of clients (piece 2B)

**Two small modules of their own.** What a client can give as security and what
a client answered in a survey belong to the client, but the module `clients` is
large enough. Loans will ask `collateral` which things are free (2E).

**The value of a thing is worked out each time.** It is the quantity times the
price of its type today, so a new gold price counts for every client at once. When
somebody valued a thing itself, such as a house, that value counts instead, with
the day of the valuation and the day when it must be valued again. The unit and
the currency of a type never change, because the quantities are in it.

**Answers keep the questions of their day.** A version of a survey never changes,
so a line has only the version and the place of each answer. Whoever asks does not
see the scores, so nobody chooses an answer for its score. Wrong answers are
crossed out and stay readable.

**Reports ask the clients who may see what.** The views of groups, extra fields and
surveys go through the view of the clients, which shows only the offices of the
person. That view has two halves of which one runs: the whole table for somebody
who sees everything, and the index by office for everybody else. A report about
one branch takes a few milliseconds among 300,000 clients.
