package domain

// RecordType은 DNS 레코드 타입을 나타낸다.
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

// IsValid는 지원하는 레코드 타입인지 확인한다.
func (t RecordType) IsValid() bool {
	switch t {
	case RecordTypeA, RecordTypeAAAA, RecordTypeCNAME, RecordTypeMX,
		RecordTypeTXT, RecordTypeSRV, RecordTypeNS, RecordTypePTR:
		return true
	}
	return false
}

// UsesTargets는 이 타입의 레코드가 Target(IP)으로 값을 표현하는지 여부이다.
// A/AAAA만 Target을 가지며, 나머지 타입은 Value를 사용한다.
func (t RecordType) UsesTargets() bool {
	return t == RecordTypeA || t == RecordTypeAAAA
}
