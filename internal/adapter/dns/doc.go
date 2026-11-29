// Package dns는 DNS 벤더 어댑터들의 상위 디렉터리이다.
// 각 하위 패키지(cloudflare, route53, google, azure)는 port.DNSProvider를 구현한다.
// RRSet 단위로 레코드를 다루는 벤더(route53, google, azure)는 공통 계층 rrset 위에서 동작한다.
package dns
