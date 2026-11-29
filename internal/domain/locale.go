package domain

import (
	"fmt"
	"slices"
)

// Locale is a UI language as a BCP 47 base language code.
type Locale string

const (
	LocaleEnglish Locale = "en"
	LocaleKorean  Locale = "ko"
)

// Locales lists the supported UI languages. The web UI has a message table for each.
var Locales = []Locale{LocaleEnglish, LocaleKorean}

// IsValid reports whether the locale is supported.
func (l Locale) IsValid() bool {
	return slices.Contains(Locales, l)
}

// CheckLocale accepts a supported locale or "" (no preference: the server default or the browser language applies).
func CheckLocale(l Locale) error {
	if l != "" && !l.IsValid() {
		return fmt.Errorf("unsupported locale %q (supported: %v)", l, Locales)
	}
	return nil
}
