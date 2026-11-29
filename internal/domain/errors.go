package domain

import "errors"

// ErrInvalid is the common cause of errors returned when input violates domain rules.
// Use cases wrap validation errors with it, and callers check with errors.Is(err, domain.ErrInvalid).
var ErrInvalid = errors.New("invalid input")
