# 3. The web portals (piece 1C)

- **One address for staff.** `/office` is the office portal, `/branch` will be the
  branch portal, `/v1` the core. So there is one sign in and one certificate, and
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
- A finished page has its own folder in `src/app`. The page `[...path]` shows
  what is still to come. A new page takes its `waits` out of `menus.ts`.
