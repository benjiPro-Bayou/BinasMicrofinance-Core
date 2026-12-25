# 37. Unusual payments and cases (piece 2K)

**The rules look after the payment, never inside it.** A job reads the new payments
every 20 seconds, adds them to one sum for each client and day, and asks the rules about the
clients who paid. A payment never waits for it, and no row is shared by all payments. The
job reads only what is surely finished: it takes a time, waits until every change that was open at that
time has ended, and reads up to there. So nothing is counted twice or left out.

**Four rules, all changed in the portal with a second person:**

| Rule | What it finds |
|---|---|
| Far more than usual | A day above an amount and above a number of times the usual day of this client. With fewer than three days of history, the missing days count as nothing |
| Many small cash deposits | Several deposits below an amount that together reach it. Very small ones are left out by a percentage |
| Money comes in and leaves at once | Most of what came in goes out again within some days |
| An account that slept is used | Money leaves an account some days after it was woken |

They count in the currency of the institution. Transfers between accounts of the same client are
left out, and money from a loan explains what is taken out afterwards. A payment that was taken back
does not count. A rule tells of a client once for the days that it looks at, not for each payment.

**The amounts are samples.** The file for Ethiopia comes with examples so that there is something to
see. Nobody from compliance has confirmed them.

**One owner decides.** The alert goes to the person with the fewest open alerts of those who may decide at that
office. Only the owner decides, with a reason, and another person of the compliance office checks it.
An alert ends with "nothing was wrong" or goes into a case.

**Nobody else hears that a case exists.** The views of alerts and cases are marked as secret in
the catalogue of actions. For somebody without them:

- the audit trail, its files and the history of a record leave these lines out,
- requests are not found, and the report about requests does not count them,
- the page of the client shows nothing. When a case ends with "higher risk" or "block", this is only
  written down in the case. It is done on the page of the client, as always, and nothing there names the case,
- messages say only that something new waits under Compliance,
- there is no report view, so the report builder cannot reach them.

**Administrators do not see cases either**, and the auditor does not. But the first people of the compliance office
need their role from somebody. So an administrator can give these rights to others, with a
second administrator, and never to a role that they have themselves. Every such step is on the audit trail.
An emergency right cannot open cases. The setup wizard asks for two people in the
compliance office, because nobody else can check their work.

**Nothing is sent outside.** A case that ends with a report holds the text for the authority. A person
sends it by the way the authority wants, and writes down the day and the receipt. Only then is the case over.

**The numbers of cases have no holes** (K-1, K-2), so nobody can say that one was hidden.

## Large cash

**One report for each client and day.** Cash that a client brings and cash that a client takes out count each by
itself, over all branches: savings, loans paid at the counter, and money sent by name with its fee. When one of them
reaches the legal amount, the day comes on a list with a last day. A compliance officer writes where the money comes from
and what it is for, and a second one approves. That makes the file for the authority, with the ID, the address and every payment.

**A file never changes.** It is stored closed, as it was made. When a payment comes later or is taken back, the day comes
back on the list and needs a new file. The old one stays, with its receipt and both names. Nothing is sent from here.

**The amount is a sample of 300,000 ETB.** A public letter of an Ethiopian bank from January 2017 with its cash
transaction reports names 300,000 birr and 15,000 US dollars
(https://www.scribd.com/document/357012741/Letter-docx). The directive that is valid today was not found, so
compliance must confirm the amount and the days.

## Payments that wait

**Asked inside the payment, before it is booked.** Four rules can hold a payment back: much money leaves a client who is
new, most of what just came in leaves, an account that was just woken is used, and money sent by name is fetched very
soon. The question reads only rows of this one client. What left on the same day counts too, so ten small
payments are one large one.

**The payment is refused, not half booked.** The teller hears that head office looks at it first, and never why.
Compliance lets it go or refuses it, with a second person. Letting it go books nothing: it is a permission for
this account, this amount and this receiver, good on that day and for one time. The teller does the payment again with
the client. Without an answer in 4 hours it is refused. A payment order of the night is tried again in the next nights,
and the permission is good for three days.

**These four rules are off until compliance turns them on.** A sample must not stop real payments.

**Blocking a client** stays on the page for client blocks. It is not built a second time.

## Ratios

**A ratio is made of parts, from the portal.** The upper and the lower part are sums of ledger accounts (with all below them and
a risk weight), the own capital, or loans. So a new directive is a form with a second person, not a new program. The state is
asked with the exact numbers: 19.999% is below 20%.

**One figure for each day, kept in the day end** after the books were checked, with the limit of that day. A later
entry for an old day does not change it. "Now" is worked out again from the books. Loans keep no past, so ratios with loans can
only be asked for today. People hear once, on the day a ratio gets worse.

**The four samples** (capital 12%, cash to savings 20%, loans more than 90 days late 5%, largest client 5%) stand on the drawn
screens. The National Bank lists directives for each of them (https://nbe.gov.et/directives/microfinance-business/page/2), but
the percentages in force were not found. Compliance must confirm them.

## Reports for the authority

**A form says what, for whom, how often and by when.** The figures come from a ready report or from own lines made of parts.
Every period gets a row with its last day. From some days before until the receipt, people hear about it every day by the
calendar, also when a day end waits.

**Make, approve, send, receipt.** One person makes the file from the books. It is kept as it is, with what the checks said:
the period is over, the books are closed, two lines are equal, and questions that the maker answers. As long as one says no,
nobody can ask for the approval. Only the maker asks, so the second person is always another one. The file has "NOT APPROVED"
in its entry in the audit trail until then. Nothing is sent from here: a person takes the file out and writes the receipt down.

**A correction is a new version with a reason.** Every version stays with its file, both names and its receipt.

**Reports are made as the one who asks,** who must see the ready report for all offices. The report program does it, with its
own limits. A file above 5 MB is refused, because it lies in the database.
