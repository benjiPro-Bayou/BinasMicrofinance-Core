# Client app, preview

The app for clients (React Native, Expo). This version shows **only the screens, with sample data**: no backend, no real account, no real money. It has no internet permission, so nothing leaves the phone.

## Where things are

| Folder | What |
|---|---|
| `src/features/` | One folder per subject: signin, home, accounts, payments, loans, budgets, miniapps, profile |
| `src/data/` | The samples, the money rules (with tests) and the small store. The real app replaces this with the client service. |
| `src/navigation/` | All pages, the bottom bar, the message at the top |
| `../../packages/ui-mobile` | Colors, fonts, icons and parts of the look |
| `../../packages/format` | Money (whole santim, never decimals) and days |
| `../../packages/languages` | The seven languages. Only the English texts exist, and they are still inside the screens. |

`android/` is made by Expo and is not in the repository.

## Work on it

```sh
cd frontend && npm install
npm run client-app        # then open it on a phone, or press w for the browser
npm run typecheck && npm test
```

APK: see `scripts/build-apk.sh`. The signing key is never in the repository.

## Samples and gaps

- Settings, App, Mode: Fancy (blue and gold, the first one) or Light (blue and white). Both looks are one set of values in `packages/ui-mobile/src/theme.ts`.
- Amounts are hidden until the client taps an eye. Settings can turn the hiding at the start off.
- The client is made up. For another name in a private build see `src/data/client.ts`.
- Settings, Preview: choose how the next payment ends, open the special screens, go back to the first samples.
- The PIN is kept only while the app is open. After that, any 6 digits open the preview.
- Not real: SMS codes, camera, files, map, push messages, calls, reading aloud.
