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
- Passwords are made on the machine, in a folder outside the repository. From
  piece 1B they come from Vault.
