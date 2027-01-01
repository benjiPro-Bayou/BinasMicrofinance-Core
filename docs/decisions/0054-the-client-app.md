# 54. The client app: join and sign in (3E)

**The phone signs, it does not only send.** Joining, signing in, a yes to another phone and a new PIN are signed with a key that is
made in the safe chip of the phone and cannot be copied out of it. A stolen PIN alone opens nothing. The module is our own, because
it is small and nobody else's code should stand between the client and the key.

**The app keeps little.** The name for the greeting, the language, the look and the state of a step that is not finished. Never a
PIN, a password or an amount. When the app was in the background for some minutes, it asks for the PIN again.

**The fingerprint opens a stored PIN, not the account.** The PIN lies in the safe storage of the phone, behind the fingerprint. The
server checks it each time like one that was typed, so its rules and locks count for everybody.

**The codes of the server become sentences in the app.** The core says `pin_locked`, the app says it in the language of the client.
An unknown code gives a general sentence with a number that staff can look up.

**A language is complete or not offered.** Half a language would mix two on one page, and a wrong sentence about a PIN does harm.
Afar waits for a person who speaks it.

**The pages of the preview are out until they have real data.** A page with invented amounts beside a real account would be a lie.
They come back from the history with 3F and 3G.
