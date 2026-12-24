# 15. Other systems (piece 1O)

- **Another system is an account like a user**, of another kind. So its roles
  stand in the same matrix, its offices count, its requests wait for a person,
  it is in the review of access, and the audit trail names it: "Payroll
  (system)". Nothing was built twice, and a rule for people holds for it too.
- **It is less than a person.** It has no password, no phone and no page. It
  never checks, and it has nothing to do with users, rights and rules for
  checkers, whatever its role says. The database view that every check of a
  right reads takes these rights away.
- **The key is made in the browser of the administrator** and shown once. Only
  its number and the SHA-256 fingerprint of its secret come to the server, so
  nobody can read a key in the database, a copy or the audit trail, and the
  request to the second person does not hold it either. A slow fingerprint as
  for passwords is not needed: the secret is 32 random bytes.
- **It works after a second person approved it.** So there is no exception to
  maker and checker.
- **Who knows a key does not check what comes with it.** The person who answers
  for the system and whoever made one of its keys count as the maker of its
  requests.
- **A key ends** after 400 days at the latest. Administrators hear it 14 days
  before. Two keys can work at once, so a change needs no stop.
- **A stop works at once** and is checked afterwards. What the system asked and
  what still waits can then not be approved, unless another key works.
- **An own limit of requests a minute and own network addresses** for each
  system. A request from elsewhere is refused and is in the audit trail.
- **One agreement for all.** A system gets the part of `contracts/api/core.yaml`
  that its roles allow, as an OpenAPI file and as a page. It is the file that
  the core checks every request against. The tests compare every answer they get
  with it, and the test run fails when an operation never gave a good answer.
- **Events go the other way through hooks** (1E). The live channel of the
  portal is only for people.
