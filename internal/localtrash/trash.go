// Package localtrash moves files to this computer's trash, where the file
// manager can put them back.
package localtrash

import "errors"

// ErrUnavailable is a place with no trash: a disk that keeps none, a network
// share. What would go there stays where it is.
var ErrUnavailable = errors.New("there is no trash here")
