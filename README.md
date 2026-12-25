# Binas Core

A microfinance and core banking system: one protected core program that holds
all the money, and separate programs around it that can fail without stopping
the branches.

| Folder | What is in it |
|---|---|
| `backend/` | The programs, in Go. `core/` is the first one; `platform/` is shared and has no business rules |
| `frontend/` | Portals (Next.js) and phone apps (React Native) |
| `contracts/` | The agreement between the screens and the programs. It is changed first |
| `deploy/` | Docker, the copies of the system, how a release goes out |
| `tests/` | Tests over several programs |
| `docs/` | Decisions and guides |

Start here:

```
make check          # format and the rules of the architecture
make test           # all tests, on a real PostgreSQL, Vault and storage in Docker
make generate       # after a change in contracts/
make images RELEASE=1
BINAS_TEST_SENDER=on deploy/environments/new-copy.sh test 1    # a complete test copy on this machine
# then open http://localhost:8080/office or /branch and sign in with the codes it printed
deploy/environments/try-out.sh                                 # the same, filled with five weeks of work
```

To try it without a machine of your own, also from a phone: [docs/guides/try-out.md](docs/guides/try-out.md).

This repository is public. Passwords, keys and data of real people never go in,
also not in tests. What exists and what does not yet: [docs/status.md](docs/status.md).
