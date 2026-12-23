# What works today

| Piece | State |
|---|---|
| 1A Project base | Ready |
| 1B to 1Q | Not started |

## 1A Project base

| Criterion | Proven by | Limits |
|---|---|---|
| A11.2 the same request sent ten times is done once and gets the same answer | `platform/change`: ten one after the other and ten at the same moment, on PostgreSQL | With a sample payment. Repeated with a real ledger entry in 1I |
| A11.9 no release while a money or permission test fails; test copies have no real data | `.github/workflows/checks.yml`; `core/internal/app`: a test program refuses live data | The test sender for SMS comes in 1E. Release images are not stored anywhere yet |
| One server at a time, with a way back | `tests/end-to-end/release_test.sh`: no request lost in a good release, two bad releases go back by themselves | Only reading requests; the load test is in 2L |

Not there yet, on purpose:

- **Nobody can sign in.** Every operation that needs a user is refused until 1F.
- **No approvals.** Each change must name its approval or a reason. Until 1H the
  reason is "approvals_not_built"; 1H removes it.
- **Vault** comes in 1B. Until then passwords are files on the server, outside
  the repository.
- **Encryption between the servers** and the second site come in 1P. The Docker
  setup here is for dev, test and training. A live setup is refused without an
  encrypted database connection.
- Old weekly parts of the request table are not removed yet; the day end (1L)
  will do it.
