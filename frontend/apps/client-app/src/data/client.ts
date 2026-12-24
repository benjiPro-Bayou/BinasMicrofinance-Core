/** The client who uses the preview. Name and birth month were chosen by the owner of this project; everything else is made up. */
const first = 'Binyam';
const last = 'Bayu';

export const CLIENT = {
  first,
  last,
  name: `${first} ${last}`,
  birth: 'February 1995',
  user: `${first}.${last}`.toLowerCase(),
  alias: `${first.toLowerCase()}.shop`,
  newAlias: `${first}.${last[0]}`.toLowerCase(),
};
