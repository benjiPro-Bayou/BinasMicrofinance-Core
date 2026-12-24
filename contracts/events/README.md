# Events

An event says that something has happened. It is saved in the same transaction
as the change, so it exists exactly when the change exists.

| Field | Meaning |
|---|---|
| `id` | UUID version 7. A reader can get an event twice and recognises it by this |
| `type` | `module.record.happened`, for example `ledger.journal_entry.posted` |
| `version` | Starts at 1 |
| `change_id` | The change that caused it |
| `business_date` | The working day of the books |
| `recorded_at` | The real time, UTC |
| `payload` | Record numbers and amounts. No names, phone numbers or ID numbers |

Rules:

- Adding a field does not change the version. Removing a field or changing its
  meaning does; the old version is then sent too until every reader has moved.
- Every type gets a JSON schema here, `type.v1.json`, before it is first sent.
- A type is never used again for something else.
- `<module>.<record>.saved` is sent for every record that somebody saves. All of
  them have the same content, `record.saved.v1.json`: which record and which
  version, never what is in it.
