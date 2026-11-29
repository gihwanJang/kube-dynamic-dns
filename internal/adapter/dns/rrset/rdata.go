package rrset

import (
	"strconv"
	"strings"

	"kube-dynamic-dns/internal/domain"
)

// maxTXTString is the maximum length (in bytes) of a single TXT string. Longer values are split into multiple strings.
const maxTXTString = 255

// ToRData converts domain.ProviderRecord.Content to zone-file rdata (Route 53, Google Cloud DNS).
//   - CNAME/NS/PTR: appends a dot to the target domain.
//   - MX ("priority host")/SRV ("priority weight port target"): appends a dot to the trailing domain.
//   - TXT: wraps the value in quotes, splitting it into multiple strings if longer than 255 bytes.
func ToRData(typ domain.RecordType, content string) string {
	switch typ {
	case domain.RecordTypeCNAME, domain.RecordTypeNS, domain.RecordTypePTR,
		domain.RecordTypeMX, domain.RecordTypeSRV:
		fields := strings.Fields(content)
		if len(fields) == 0 {
			return content
		}
		fields[len(fields)-1] = FQDN(fields[len(fields)-1])
		return strings.Join(fields, " ")
	case domain.RecordTypeTXT:
		return QuoteTXT(content)
	}
	return content
}

// FromRData is the inverse of ToRData.
func FromRData(typ domain.RecordType, rdata string) string {
	switch typ {
	case domain.RecordTypeCNAME, domain.RecordTypeNS, domain.RecordTypePTR,
		domain.RecordTypeMX, domain.RecordTypeSRV:
		return strings.TrimSuffix(rdata, ".")
	case domain.RecordTypeTXT:
		return UnquoteTXT(rdata)
	}
	return rdata
}

// FQDN appends a trailing dot (unless one is already present).
func FQDN(name string) string {
	if strings.HasSuffix(name, ".") {
		return name
	}
	return name + "."
}

// SplitTXT splits a TXT value into strings of at most 255 bytes. An empty value yields a single empty string.
func SplitTXT(s string) []string {
	out := []string{}
	for len(s) > maxTXTString {
		out = append(out, s[:maxTXTString])
		s = s[maxTXTString:]
	}
	return append(out, s)
}

// QuoteTXT converts a TXT value to quoted zone-file string(s). Example: `"v=spf1 -all"`
func QuoteTXT(s string) string {
	parts := SplitTXT(s)
	for i, p := range parts {
		p = strings.ReplaceAll(p, `\`, `\\`)
		parts[i] = `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
	}
	return strings.Join(parts, " ")
}

// UnquoteTXT joins quoted TXT string(s) back into the raw value.
// It decodes the \" \\ and \DDD (decimal byte) escapes. Input that does not start with a quote is returned as is.
func UnquoteTXT(s string) string {
	if !strings.HasPrefix(s, `"`) {
		return s
	}
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			inQuote = !inQuote
		case !inQuote: // Whitespace between strings
		case c == '\\' && i+3 < len(s) && isDigits(s[i+1:i+4]):
			n, _ := strconv.Atoi(s[i+1 : i+4])
			b.WriteByte(byte(n))
			i += 3
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
