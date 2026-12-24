# Bring in the clients of an old system

For those who prepare the files. Every file is a table with headings, as Excel
or CSV. Download the template first: Office portal, Administration, All
organization, Bulk import. It shows each column with a hint, and only the columns
that fit your lists, levels and countries.

## The order

1. **Offices** and **Employees**, because clients belong to them.
2. **Persons**. One row for each person.
3. **Companies**. One row for each owner; the first row of a company has all of
   its data. An owner who is a client too is named by the number.
4. **Centers and groups**, the centers first in a file of their own.
5. **Members of groups**. All members of a group stand in the same file.

Each file is tried first and adds nothing. You see every wrong row with the
reason. Then a second person agrees, and the good rows come in. Mend the wrong
ones and send them again in a new file.

## What is wrong, and what is only missing

- **Wrong**, so the row stays outside: an unknown office or member of staff, a
  number that was there already, a paper that another client has, or a client who
  is very likely there already (the same name and day of birth in the same
  office, or the same phone, day of birth and a name that sounds alike). When it
  really is somebody else, write the other number into "Not the same as".
- **Missing**, so the client comes in and stands on the list "Data missing":
  gender, phone, address, papers, photo, signature, real owners.
- A number of a paper alone proves nothing. The branch adds a photo of the paper
  when the client comes.
- **Level**: write the level that the client had. It counts for as many days as
  your compliance office has set (at first 365), so that nobody stands without
  money on the first day. After that only the papers count.
- Names that people write in their own letters have a column of their own. The
  other names need Latin letters, because the watch lists are written that way.

## Large files

A CSV file holds up to one million rows and 100 MB, an Excel file 100,000 rows.
Make one file for each district: three files go on side by side on each server.
On a small test computer 650 to 750 clients came in each second, so ten million
fit into one night and a day.
