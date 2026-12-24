# Connect another system

For those who write a program that works with Binas Core, such as a payroll
program or a credit bureau.

## What an administrator does

1. Administration, System, All, **Other systems**, New system. Say what it is
   for, who answers for it and from which network addresses it comes.
2. Tab **Roles**: give it a role. A role of its own with a few rights is better
   than the role of a person.
3. Tab **Keys**: make a key, copy it and hand it over in a safe way. It is shown
   once.
4. Tab **Services**: download the OpenAPI file and hand it over too.

Every one of these steps waits for a second person.

## What the program does

    curl 'https://<address of the institution>/v1/funds' \
      -H 'Authorization: Bearer binas_...'

- **Keep the key in a store for secrets**, never in code or in a file that is
  copied along. Whoever has it can ask in the name of the system.
- **Read** with GET. Lists have `limit` and give `next`; send it as `cursor` for
  the next part. It is missing in the last part.
- **Change** with PUT, POST or DELETE and the header `Request-Number`, a UUID of
  version 7 that you make and save before the first try.
- **After a lost answer send the same request with the same number.** You get
  the first answer, and nothing happens twice. A new number means a new request.
- **202 means that a person must approve.** The answer holds `request_id`. Ask
  `GET /requests/{request_id}` for its `state`: `waiting`, `approved`,
  `rejected`, `sent_back` or `ended`. Every few minutes is enough. The header
  `Request-Note` tells the person why, encoded as in an address.
- **A new record gets its key from you**: a UUID of version 7 in the address and
  `version` 0. To change it, send the `version` that you read. When somebody was
  faster you get 409: read it again.
- **A problem** comes as `application/problem+json`. Work with `code`, which
  stays the same; `message` is for people. Write `reference` into your log: with
  it we find the request here.

| Status | What to do |
|---|---|
| 400, 422 | The request is wrong. `field` names the place. Do not send it again as it is |
| 401 | The key is wrong, stopped or over |
| 403 | The role does not allow this, or the address of your network is not on the list |
| 404 | It does not exist, or it belongs to an office that you do not see |
| 409 | It does not fit what is there now. Read again |
| 429, 503 | Wait at least a minute (429) or some seconds (503) and send the same again |

- **Amounts** are text with a point, such as `"1250.50"`, with their currency.
  Never turn them into a floating number.
- **New fields** can come into an answer in a later release. Ignore those that
  you do not know. A field or an address goes away only with a new version
  after `/v1`.
- **To hear of events** ask the administrator for a hook. It sends you the event
  and the number of the record, signed; the details you read here.
