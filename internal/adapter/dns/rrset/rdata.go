package rrset

import (
	"strconv"
	"strings"

	"kube-dynamic-dns/internal/domain"
)

// maxTXTString은 TXT 문자열 하나의 최대 길이(바이트)이다. 더 긴 값은 여러 문자열로 나눈다.
const maxTXTString = 255

// ToRData는 domain.ProviderRecord.Content를 존 파일 형식 rdata로 바꾼다 (Route 53, Google Cloud DNS).
//   - CNAME/NS/PTR: 대상 도메인 끝에 점을 붙인다.
//   - MX("우선순위 호스트")/SRV("우선순위 가중치 포트 대상"): 마지막 도메인 끝에 점을 붙인다.
//   - TXT: 따옴표로 감싸고, 255바이트보다 길면 여러 문자열로 나눈다.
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

// FromRData는 ToRData의 반대이다.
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

// FQDN은 끝에 점을 붙인다 (이미 있으면 그대로).
func FQDN(name string) string {
	if strings.HasSuffix(name, ".") {
		return name
	}
	return name + "."
}

// SplitTXT는 TXT 값을 255바이트 이하 문자열들로 나눈다. 빈 값은 빈 문자열 하나이다.
func SplitTXT(s string) []string {
	out := []string{}
	for len(s) > maxTXTString {
		out = append(out, s[:maxTXTString])
		s = s[maxTXTString:]
	}
	return append(out, s)
}

// QuoteTXT는 TXT 값을 따옴표로 감싼 존 파일 문자열(들)로 바꾼다. 예: `"v=spf1 -all"`
func QuoteTXT(s string) string {
	parts := SplitTXT(s)
	for i, p := range parts {
		p = strings.ReplaceAll(p, `\`, `\\`)
		parts[i] = `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
	}
	return strings.Join(parts, " ")
}

// UnquoteTXT는 따옴표로 감싼 TXT 문자열(들)을 이어 붙인 원문으로 바꾼다.
// \" \\ 와 \DDD(10진수 바이트) 이스케이프를 푼다. 따옴표로 시작하지 않으면 그대로 반환한다.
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
		case !inQuote: // 문자열 사이 공백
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
