# 22. Loan applications (piece 2E, the first half)

**An application is its own record, and a loan account will begin with it.** The
module `loans` keeps who asks for how much, what speaks against it, who said yes
and what the client answered. Paying out needs an application in the stage
"ready". One application of a group is one part for each member, with an own
amount, own terms and an own answer.

**Terms come from `products.LoanContract` and from nowhere else.** Until somebody
says yes they are worked out anew each time, with the product, charges and
calculation rule of that day. With the yes the whole contract is kept, and the
preview, the facts sheet and later the loan read the same one.

**The yes is the yes of the second person.** Who sends a decision names the
amounts, and who checks says yes or no, by amount like any money action. All
checks run again at that moment, one decision after the other, so two loans
cannot use the same security or the same rest of a limit. The credit committee is
an action of its own that always needs two persons; no rule can make it fewer.

**A check says fine, look, higher or stops.** "Look" is for a person to judge,
"higher" is for the committee, and "stops" means no yes. A client who is on a
watch list gets the same words as one who is not looked at yet, because a branch
must not learn of it.

**Only what is approved uses up a security or a limit.** Before that nobody has a
right to it. An offer that ran out counts until somebody takes it back, because
nothing should change without a person.

**Lending limits are parts of the own capital in the ledger** of today: equity with
the income and expenses that are not closed yet. Clients who are connected with
each other, also through somebody else, count as one borrower. A guarantee counts
like a loan, but not twice within the same circle.

**The facts sheet is kept as the client saw it.** Its words are a setting for each
language. English is built in. Without words in the language of the client
somebody must read the sheet out, and the answer says so.

**A guarantor is a registered client.** So the papers, the watch list and the phone
are there already, and what somebody guarantees is seen in one place.
