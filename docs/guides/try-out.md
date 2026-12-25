# Try everything by hand

A test copy with five weeks of work of an invented institution: 6 offices, 20
staff, about 100 clients, savings, deposits, groups, loans, complaints and a closed
month. All names, phones and papers are made up. No SMS goes out and no money
moves.

## Open it from a phone

You need a GitHub account and Chrome, not the GitHub app.

1. Open
   <https://codespaces.new/benjiPro-Bayou/BinasMicrofinance-Core/tree/main>
   and press **Create codespace**. GitHub starts a machine for you. 2 cores are enough.
2. Wait about ten to fifteen minutes. The window at the bottom shows how far it is.
   You may close the page and come back at <https://github.com/codespaces>.
3. At the end the window shows two addresses and the password. Open them in Chrome,
   in the browser where you are signed in to GitHub. Nobody else can open them.

The address is the one of the page of the machine with `-8080.app` in it: from
`https://NAME.github.dev` it becomes `https://NAME-8080.app.github.dev/office` or
`/branch`.

- The machine stops half an hour after the last use. Open it again at
  <https://github.com/codespaces>; everything is still there after a minute.
- A free GitHub account has 120 core hours a month, which is 60 hours on 2 cores.
  Without a payment method GitHub stops at the end of them and costs nothing.
- When you are done, delete the machine at <https://github.com/codespaces>.
- To begin again from the start, type in the window:
  `deploy/environments/try-out.sh again`.

On a computer with Docker and Node: `deploy/environments/try-out.sh`, then
<http://localhost:8080/office> and `/branch`.

## Who is who

The password is the same for everybody. The code of the second step is on the
screen, because this is a test copy. Two people at once: one in a normal tab, one in
an incognito tab.

| Username | Work | Office | Portal |
|---|---|---|---|
| `martha.assefa`, `biniam.haile` | Teller | Bole | Branch |
| `ruth.kebede` | Supervisor | Bole | Branch |
| `samuel.lema` | Branch manager | Bole | Branch |
| `selam.girma`, `daniel.mekonnen` | Loan officer | Bole | Office |
| `sara.worku`, `mikael.tadesse`, `liya.solomon` | Teller, supervisor, manager | Merkato | Branch |
| `elias.negash` | Loan officer | Merkato | Office |
| `tewodros.alemu` | District manager | Addis Ababa district | Branch |
| `fitsum.abera` | Back office, pays loans out | Head office | Office |
| `helen.desalegn` | Accountant | Head office | Office |
| `yared.bekele` | Finance manager | Head office | Office |
| `rahel.tefera`, `kaleb.fikre` | Compliance | Head office | Office |
| `nardos.gebre`, `robel.ayele` | Credit committee | Head office | Branch |
| `marta.demissie` | Chief executive | Head office | Office |
| `winta.hagos` | Auditor, sees and changes nothing | Head office | Office |
| `abel.desta`, `hana.tesfaye` | Administrators | Head office | Office |

Nothing counts before a second person says yes. So each exercise names two people.

## What to try

**A deposit.** `martha.assefa`: Deposit, write "Almaz", choose the client, an amount,
Send for approval. `ruth.kebede`: To check, Check, Approve. The page of the teller
changes by itself and offers the receipt.

**A withdrawal that waits.** `martha.assefa` asked for 15,000 for Almaz. `ruth.kebede`
finds it under To check. Up to 5,000 a day a client gets without a second person; the
supervisor reads those later under Small withdrawals.

**A loan from the yes to the money.**

1. `samuel.lema`: Loans, Check. Look at the checks beside the request, then Approve.
2. `daniel.mekonnen`: Back office, Loan applications, the client, Facts sheet. At the
   end choose any picture as the signed sheet, tick that somebody read it out, send.
   `samuel.lema` approves it.
3. `fitsum.abera`: the same application, Pay out, Send for approval. `samuel.lema`
   approves it under Payouts. The money is on the savings account of the client.

**A loan payment.** `martha.assefa`: Loan payment, write "Yonas Lemma". The page says
how late the loan is and what the payment does. `ruth.kebede` approves.

**A new client.** `selam.girma`: Clients, New client. Take the photos with the phone.
`samuel.lema` approves.

**A group.** `selam.girma`: Collection sheets, New sheet, the group "Selam savers". A
teller counts the cash under Collection sheets. A tenth of each loan of the group stays
held in the savings of the member until it is paid back.

**Late loans.** `selam.girma`: Late loans. Write down a call and a promise.

**The books.** `helen.desalegn`: Accounting, Balance sheet, Trial balance, Provisions,
Closures. The rent of the branch waits for `yared.bekele` under To check.

**Compliance.** `rahel.tefera`: Cases, Limits and ratios, Watch list, Reports.

**Rights.** `abel.desta`: Administration, Roles. Take a right away from a role;
`hana.tesfaye` approves. That menu is gone for everybody with the role. The Audit
trail shows who did it.

**The end of the day.**

1. Each teller with an open drawer, `martha.assefa`, `biniam.haile` and `sara.worku`:
   End of day, count the notes until the difference is 0, send. The supervisor of the
   office approves.
2. At half past midnight the program ends the day by itself. To do it at once:
   `abel.desta`, Administration, Jobs, Run now beside Day end; `hana.tesfaye` approves.
3. The next day begins. A teller opens the drawer with cash from the vault.

A day does not end while a drawer is open. When the date on the screen stays behind
the calendar, close the drawers first.

## What is not real here

- SMS and e-mail are shown and not sent. Provider, words of the letters, legal
  amounts, rates and the chart of accounts are samples.
- Pages that say "Still to come" belong to later stages: partners, companies,
  salaries, currency exchange, the client app.
- The texts are English.
- What each part can do and what not yet: [status.md](../status.md).
