# 56. Paying from the client app, cards and budgets (3G)

**First the question, then the yes.** The app asks the core what a payment costs and who gets it. The core keeps its answer under a
number for some minutes. The yes carries that number, the total, the PIN and a signature of the phone over both. So nobody can change
the amount between the last look and the payment, and the same yes sent twice pays once. When the amount or the fee changed in between,
nothing is paid and the client looks again.

**"Paid" is said only when it is so.** Without an answer of the partner the receipt says "being checked". The prepaid code is part of
the bill: without it the payment is still being checked. Money that did not arrive comes back with its fee.

**Cards, names and budgets live in the program for clients.** They are not in the core, so no staff screen, report or partner can show
them. The names are sealed in the database. The core only counts what was paid, and the program for clients sorts it into categories.

**No card is chosen for the client.** Until the client picks one, the app asks each time. A card that has too little stays chosen and
says so: the app never takes another one alone. When the card that pays by itself is closed, blocked or gets a second owner, the app
says it and asks again. Only an open savings account in the currency of the country can pay by itself.

**A budget informs and never stops.** It counts payments and their fees of the month, less what came back. Own moves, loan payments,
exchange and cash do not count. The message at a level names neither the category nor an amount, because it can appear on a locked phone.

**The QR code has no name in it.** It holds the institution, the account and perhaps an amount. The name always comes from the server,
so a printed code cannot pretend to be somebody else. A code of another institution is refused. The camera looks only for codes and
takes no picture.

**Who has no account can pay a bill in cash.** The teller writes the name and the phone. When the bill is not paid, the cash with its
fee waits under an own ledger account. Any branch gives it back once, against the receipt and an ID.

**Known limits.** A level could be told twice if the answer of the core gets lost on the way. Looking up an account number counts as a
search, so that nobody collects names. Arrangements of cards do not move along when two clients are joined into one.
