package domain

// RecordType is a DNS record type.
type RecordType string

const (
	RecordTypeA     RecordType = "A"
	RecordTypeAAAA  RecordType = "AAAA"
	RecordTypeCNAME RecordType = "CNAME"
	RecordTypeMX    RecordType = "MX"
	RecordTypeTXT   RecordType = "TXT"
	RecordTypeSRV   RecordType = "SRV"
	RecordTypeNS    RecordType = "NS"
	RecordTypePTR   RecordType = "PTR"
)

// IsValid reports whether the record type is supported.
func (t RecordType) IsValid() bool {
	switch t {
	case RecordTypeA, RecordTypeAAAA, RecordTypeCNAME, RecordTypeMX,
		RecordTypeTXT, RecordTypeSRV, RecordTypeNS, RecordTypePTR:
		return true
	}
	return false
}

// UsesTargets reports whether records of this type express their value as Targets (IPs).
// Only A/AAAA have Targets; other types use Value.
func (t RecordType) UsesTargets() bool {
	return t == RecordTypeA || t == RecordTypeAAAA
}
