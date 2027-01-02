# Field app

The app of the loan officers (React Native, Expo). It works a whole day without a connection and sends everything later. It talks only with the core, under `/field/v1`. Decision 61 says why it is built like this, `docs/status.md` what is proven and what is not.

## Where things are

| Folder | What |
|---|---|
| `src/data/server.ts` | The only place that asks the server |
| `src/data/vault.ts`, `seal.ts` | What is on the phone, encrypted. The PIN opens it |
| `src/data/session.ts` | Signing in, letting the phone in, locking, erasing |
| `src/data/reads.ts` | The day on the phone, and how old it is |
| `src/data/queue.ts`, `line.ts`, `merge.ts` | What waits to be sent, in order, and what happens when somebody else changed the same |
| `src/features/` | One file per subject |
| `../../packages/ui-mobile`, `../../packages/languages` | Parts and texts, shared with the client app |

`android/` and `ios/` are made by Expo and are not in the repository.

## Work on it

```sh
cd frontend && npm install
EXPO_PUBLIC_SERVER=http://10.0.2.2:8084 npm run start -w @binas/field-app   # a phone or an emulator
npm run typecheck && npm test
make -C .. test-portal                                                       # with a browser in place of a phone
```

## Build for Android

```sh
EXPO_PUBLIC_SERVER=https://field.example.com BINAS_KEYSTORE=/safe/place/field.p12 \
BINAS_KEYSTORE_PASSWORD_FILE=/safe/place/password.txt npm run apk -w @binas/field-app
```

The address is fixed when the app is built and must be `https`. The key and its password are never in the repository. It needs a key of its own, not the one of the client app.
