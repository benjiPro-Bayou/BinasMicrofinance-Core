# Client app

The app of the clients (React Native, Expo). It talks only with the program for clients (`backend/client`), under `/app/v1`. What works so far: choose a language, join, prove who you are, sign in with a PIN, change the phone, new PIN and password, settings. Accounts, payments and loans come with the next pieces, see `docs/status.md`.

## Where things are

| Folder | What |
|---|---|
| `src/data/server.ts` | The only place that asks the server |
| `src/data/session.ts` | Joining, signing in, locking: every step that the phone signs |
| `src/data/store.ts` | What the phone keeps. Never a PIN, a password or an amount |
| `src/features/` | One folder per subject: signin, home, profile |
| `modules/phone-key/` | The key of the phone. It is made inside the safe chip (Android Keystore, Secure Enclave) and cannot be taken out. The browser version is for tests only |
| `../../packages/ui-mobile` | Colors, fonts, icons and parts of both looks |
| `../../packages/languages` | The texts of the other languages and what is still missing |

`android/` and `ios/` are made by Expo and are not in the repository.

## Work on it

```sh
cd frontend && npm install
EXPO_PUBLIC_SERVER=http://10.0.2.2:8083 npm run client-app   # a phone or an emulator
npm run typecheck && npm test
make -C .. test-portal                                       # with a browser in place of a phone, against the real programs
```

## Build for Android

`scripts/build-apk.sh` needs the address of the institution and a signing key:

```sh
EXPO_PUBLIC_SERVER=https://app.example.com BINAS_KEYSTORE=/safe/place/app.p12 \
BINAS_KEYSTORE_PASSWORD_FILE=/safe/place/password.txt npm run apk
```

The address is fixed when the app is built and must be `https`. The key and its password are never in the repository. Who loses the key cannot update the app any more, so keep two copies in two safe places.

Every new version needs a higher `version` and `versionCode` in `app.json`. Staff say in the portal which version is the lowest that may still sign in.
