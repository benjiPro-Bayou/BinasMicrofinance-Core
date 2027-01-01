# 44. Payments through partners (second part of 3A)

**A separate program talks to partners.** It holds the connections to the outside and no money. The core holds the
money and no door to the outside. When the partner program is down, the counter, the ledger and the client app go on, and
payments to other banks wait.

**The money leaves the account before the message leaves the house.** One transaction takes the money from the client,
puts it on the clearing account and notes the payment. A moment later the background work sends it. So nothing
can be sent that was not paid for, and a restart loses nothing.

**Every message has a number and goes out once.** The partner program writes the message down before it sends it. If the
core asks again with the same number, it gets the kept answer, or "unknown" when nobody knows what became of it. Only
questions are repeated, never payments.

**"No answer" is not "no".** Without a clear answer the payment goes on hold, the client is told, and the partner is asked
again with growing pauses. The money comes back only when the partner says that it failed. If the partner cannot be
asked, a person calls there and writes the answer down, and a second person checks it.

**The second partner gets a payment only when the first one surely did not get it,** which means that no connection was
made at all. A payment that may have arrived is never sent a second time another way.

**The client says yes to a name and a total.** The teller asks the partner for the name and the system for the fee. The
payment is refused if the total has changed since.

**Free money there is checked under a lock.** Payments on their way are taken off what lies with the partner, so two
payments of 700 cannot both go out of 1,000. Every night the sum of the payments on their way is compared with what is
held back.

**Real payments start only after tests and a second person.** The tests belong to the exact connection and services: if one
of them changes, they have to pass again. Stopping works at once and is checked afterwards, because waiting for a
second person could cost money. Starting again needs an approval.

**A service stops by itself after too many failures in a row.** Somebody has to open it again. An unknown answer
code never counts as paid or failed, and raises an alert.

**The record of messages hides people.** Names, numbers and keys are covered before anything is written. The record helps to
find a mistake in the connection, not to look up a client.

**Our side of a payment is booked at the top office,** because the contract and the account at the partner belong to the whole
institution. The fee and its tax belong to the branch of the client.
