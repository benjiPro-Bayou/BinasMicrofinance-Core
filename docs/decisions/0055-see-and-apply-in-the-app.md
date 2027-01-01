# 55. See and apply in the client app (3F)

**A request is a letter, not an application.** What a client asks for in the app (a loan, an account, shares, a correction of the own
data) waits in its own list. Staff look at it and do the work in its usual place, with its usual checker. So the app opens no second
way around the rules, and nothing that a client writes becomes data of the institution by itself. When the work is made from the
request, the client follows it in the app until the money is paid out.

**The cost comes from the core.** The app shows the same calculation that the branch uses, before the client sends anything. The app
itself never counts interest. It only adds the balances of the client's own accounts, with whole numbers and not with floating point.

**Joint accounts and company accounts are not there at all.** The core leaves them out, so the app cannot show one by mistake.

**The app keeps no amounts on the phone.** Pages read again when the client comes back to them. The memory is emptied with the lock.
Only the order of the cards, which ones show and what is in the pocket stay on the phone, without numbers of accounts that somebody
could use.

**Amounts are hidden each time, and each button shows one thing.** A card, the total, the newest payments and the statement have a
button each. Hidden amounts are always six dots, so their length says nothing, and a screen reader says "hidden".

**The PDF is made and closed on the server.** The client program draws it from the same lines as the screen, closes it with the
password of the client and forgets the password. It keeps the number and a fingerprint of the file. Whoever gets the file can ask the
page for checks whether the number is ours and whether the file was changed. The page never says whose file it is.

**One set of words.** The PDF takes its texts from the languages of the app. `make generate` copies them, and a test fails when a text
of the page is missing.

**The inbox is the record of messages.** Every message is written there first and cannot be switched off. SMS and later push are only
ways to tell about it. Codes never go to the inbox.

**A yes to a guarantee needs the PIN** and can be changed until the branch has decided about the loan. Nobody is a guarantor because
another person wrote the name.
