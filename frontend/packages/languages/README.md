# Languages of the client app

The English text in the source is the key: `t('Hello {name}.', { name })`. The other languages stand in `src/texts/`, one file each. `npm test -w @binas/languages` fails when a text is missing, is left over or loses something in braces.

- **Afar is not translated.** The file is empty, so the app does not offer Afar. It needs a person who speaks it.
- French, Amharic, Tigrigna, Oromic and Somali were written by a computer. A person who speaks the language must read them before real clients use the app, above all the texts about the PIN, the password and lost phones.
- A table for that work: `npm run sheet -w @binas/languages -- aa > afar.csv`.
- The PDF statement uses the same files. Its texts are listed in `contracts/texts/statement.json`, and `make generate` copies them to the client program.
- Names of products, menus and messages by SMS are not here. Staff write them in the portal.
