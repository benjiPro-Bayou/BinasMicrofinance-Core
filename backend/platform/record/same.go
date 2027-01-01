package record

import "errors"

// Same says that everything is already as it was asked for, so there is
// nothing to write down.
var Same = errors.New("record: nothing changed")
