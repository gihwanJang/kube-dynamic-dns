package port

import "errors"

// ErrNotFound is returned when the repository cannot find the requested item.
// Callers check with errors.Is(err, port.ErrNotFound).
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a value that must be unique (such as a username) already exists.
var ErrConflict = errors.New("already exists")
