# 59. Online banking (3J)

**A browser is a registration beside the phone.** A client has one active phone and, if wanted, one online banking. It has its own
number, its own lower limit in the first days, and staff block it like a phone. Blocking one leaves the other. The first time needs the
password, a code by SMS and one more proof: the yes on the phone with the same number on both, pictures of the ID, or a visit. So a
stolen password and a stolen SIM card together open nothing.

**The browser keeps no secret.** A PIN that a phone signs with cannot be used in a browser, because nothing there is as safe as a
phone. The session lies in a cookie that no script can read and no other site can send. Who does nothing is signed out. Personal data
never stands in an address.

**Each payment to somebody else needs a new code.** It comes from an authenticator app, or by SMS for who has none, because Sol decided
that the app is not a must. Money between own accounts and the payment of the own loan need none: it stays with the client. Changes that
open a door, such as a new short name, a guarantee or another authenticator app, need a code too. The app has ten recovery codes, shown
once.

**Somebody new gets less.** In the first days after the first payment a receiver gets at most a set sum, all payments together. It
counts only online, where a stolen password is the usual danger. Starting values are 3 days and ETB 5,000, chosen without Sol. Two
persons change them in the back office.

**The same services, the same program.** Online banking asks the client program like the app, so balances, statements and limits come from
one place and cannot differ. Texts and rules that both show are in one package, `client-parts`. A test compares the menus, so a service
that the app gets and online banking does not have makes the checks fail. Only reading a code with the camera is left out. The menu
builder can close each page; then the page and its address are closed.

**The pages are a portal of their own.** They are built with Next.js like the staff portals and stand behind the entry for clients. They
hold no data, and the entry for clients still does not reach the core or the screens of the staff.

**Repeating payments are standing instructions.** They are the ones that branches set up, so they run in the same night. They go only to
accounts of this institution, because nobody is there to answer when another bank refuses at night.
