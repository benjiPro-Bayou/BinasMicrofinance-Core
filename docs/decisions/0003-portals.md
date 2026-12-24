# 3. The web portals (piece 1C)

- **One address for staff.** `/office` is the office portal, `/branch` the branch
  portal, `/v1` the core. So there is one sign in and one certificate, and
  the cookie never leaves this address. Each portal is still an own program with
  its own release.
- **A portal has no data and no secret.** It serves the screens; the browser asks
  the core. What a person may see is decided in the core, whatever a menu shows.
- **Shared parts** are in `frontend/packages/ui-web`, in plain CSS. A workspace
  sets one color, `--main`. A color on which white words cannot be read (contrast
  below 4.5) is refused.
- **Only our own scripts run.** Each answer has a new number, and the browser runs
  only scripts that carry it. For this reason no page is made in advance.
- **Fonts and icons come from our own server**, because offices may have no
  internet.
- **A copy that is not live says so** on top of every page.
- **Parts of both portals** are in `frontend/packages/staff-web`: sign in, frame,
  menus, requests, profile, reports, and what a page needs to read and save.
  `ui-web` stays for parts that know nothing of the core. A part that only one
  portal needs stays in that portal, in `src/shared`.
- **The menus of both portals are together**, in `staff-web/src/menus`, so the
  switch on top of the menu can offer work in the other portal. It is shown only
  to those who have rights there. A page of the other portal is loaded as a
  whole, because it is another program, maybe of another release.
- **The page of requests has the address `to-check` in every kind of work**, so a
  link to a request works everywhere. For a teller it shows only the own ones. A
  request is corrected in the portal where it was made.
- A finished page has its own folder in `src/app`. The page `[...path]` shows
  what is still to come. A new page takes its `waits` out of the menu.
