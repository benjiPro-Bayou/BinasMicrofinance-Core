# 16. Live servers, copies and recovery (piece 1P)

How it is set up and used stands in `deploy/live/README.md`.

- **One plan, many machines.** `plan.py` makes the settings, the firewall, the
  names, the certificates and the list for the monitoring from one file. So a
  machine cannot be in the monitoring and missing in the firewall.
- **Containers on the network of the machine.** The firewall then sees who is
  really asking, and one list of ports is true. Docker opens nothing by itself.
- **Patroni with three deciders for the database.** We do not write our own
  switch between two servers: that is where money gets lost. Patroni 4.1, not
  the 5.0 of this month.
- **A payment is confirmed when the copy on the same site has it.** When there
  is no copy, work goes on alone and an alert goes out. The other choice, to
  stop all branches because one server broke, is worse with one
  copy. A third database at site 1 would allow to have both.
- **The second site follows a moment behind.** Waiting for it would make each
  payment as slow as the line, and stop all payments when the line is cut.
- **No program changes the site, a person does.** From site 2 a lost site and a
  cut line look the same. Each change has a higher number. A site asks the other
  one before it starts and every few seconds after that, and the lower number
  stops. So two sites take payments at the same time only while the line is
  cut, and only when somebody started site 2 although site 1 was still working.
- **A lost site keeps its old data** when it comes back. They may hold payments
  that clients have a receipt for.
- **Backups go to both sites**, closed with a password, and the key of a
  database server cannot destroy an older version of them.
- **No passwords between database servers.** They know each other by certificate.
- **An own authority for certificates, without a network.** Let's Encrypt would
  need the servers to be reachable from outside, and a program that hands out
  certificates would be one more part that can stop everything.
- **Reports read the copy.** They first wait until the copy has the row of
  their own run, so a report never misses what was there when it was asked for.
- **A machine that starts again waits for a person** who gives its programs the
  access to the Vault. That is the price for a stolen disk that is worth nothing.
- **The Vault of site 2 comes from the backup.** Vault copies itself between
  sites only in the paid edition.
- **Monitoring at both sites**, and each watches the other. It reads the
  lines with `alert` of our programs, so a new alert needs no new rule.
