# 7. Roles and rights (piece 1G)

- **Nothing about roles is fixed in the program.** A role is a row with a name, a
  reach (own office, own and below, all), and optional limits: working hours, a
  known network, an authenticator app. Its rights are cells of the matrix: None,
  See, Make, Check, or Make and check.
- **The core asks for the rights at every request**, from the database. So a
  change counts from the next click, on every server.
- **The server decides, the screen only follows.** Menus and buttons hide what a
  user cannot do, but a hidden button is never the protection.
- **"See" on an action opens what a person must read to do it.** The list of
  actions says which (`Needs`), so nobody has to know them by heart.
- **Nobody gives a right that they do not have**, not for more offices than the
  own ones, and nobody makes the own role looser or changes the own roles. An
  action that no role holds yet is the exception, because somebody must be first.
- **Two active administrators always stay.** An administrator is anybody who can
  give roles and change rights in all offices, whatever the role is called.
- **Every change of the matrix is a version.** To use an older one again makes a
  new version. Rights that did not exist then stay without.
- **Emergency access is one right for 1 to 12 hours**, for all offices, and two
  other people must agree within 24 hours. Rights over users and roles cannot be
  given like this, or the hours could be made longer.
- **An access review ends what nobody confirmed.** That is strict on purpose, so
  the last two administrators are kept and everybody is told in time.
- **Refused tries are in the audit trail** beside the changes, so a search for a
  person shows both.
