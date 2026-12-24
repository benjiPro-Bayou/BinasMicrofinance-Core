# The four copies of the system

| Copy | For | Data |
|---|---|---|
| dev | Building | Samples |
| test | Trying a release before it goes out | Samples |
| training | Teaching staff | Samples |
| live | The institution | Real |

- `new-copy.sh` makes a dev, test or training copy. It always starts empty. There
  is no command that copies live data into another copy, and the script refuses
  to make a live one.
- Each database knows which copy it is. The program compares this with its own
  settings and does not start when they differ, so a test program can not open
  live data.
- The settings and the access to the Vault are made on the machine, in a folder
  outside the repository. Database passwords come from the Vault and change by
  themselves. After a restart of the machine, open the Vault with
  `deploy/vault/unseal.sh <copy>`.
- `BINAS_TEST_SENDER=on new-copy.sh <copy> <release>` makes a copy that needs no SMS
  company: choose "Test sender" in External services, and the text and code are
  shown instead of sent. The live system refuses to start with this.
