# DNS 벤더

지원하는 DNS 벤더 어댑터(Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS)와 동작 방식입니다.

## Cloudflare DNS

`internal/adapter/dns/cloudflare`가 Cloudflare API v4로 `port.DNSProvider`를 구현합니다. 클라이언트 하나가 Zone 하나를 관리합니다.

| 동작 | API |
|---|---|
| 목록 | `GET /zones/{zone}/dns_records?name.exact=&type=&page=&per_page=100` (모든 페이지를 이어서 조회) |
| 조회 | `GET /zones/{zone}/dns_records/{id}` |
| 생성 | `POST /zones/{zone}/dns_records` |
| 수정 | `PUT /zones/{zone}/dns_records/{id}` (전체 덮어쓰기) |
| 삭제 | `DELETE /zones/{zone}/dns_records/{id}` |

- **인증:** API Token(`Authorization: Bearer`)을 씁니다. 토큰에는 해당 Zone의 **Zone → DNS → Edit** 권한이 필요합니다. 오류 메시지와 로그에는 토큰을 남기지 않습니다.
- **오류:** HTTP 404(예: 코드 81044 "Record does not exist")는 `port.ErrNotFound`로 바뀝니다. 그 밖의 실패는 Cloudflare 오류 코드와 메시지를 담아 반환합니다(예: 81058 동일 레코드 존재).
- **프록시:** `CLOUDFLARE_PROXIED=true`면 A/AAAA/CNAME을 프록시(주황 구름) 레코드로 만들고 TTL을 자동(`1`)으로 보냅니다. 다른 타입에는 `proxied`를 보내지 않습니다.
  - 주의: 프록시 레코드는 DNS 응답에 원본 IP가 아니라 Cloudflare IP가 나갑니다. 헬스체크 결과로 원본 IP를 빼고 넣는 용도라면 보통 `false`가 맞습니다.

```go
rec, err := services.DNSRecords.Create(ctx, domain.ProviderRecord{
    Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300,
})
```

## AWS Route 53 · Google Cloud DNS · Azure DNS

`DNS_PROVIDER`로 벤더를 고릅니다. 세 벤더는 Cloudflare와 달리 레코드를 **이름+타입 묶음(RRSet)** 단위로 다루고, 값별 ID와 메모(comment)가 없습니다. 그래서 `internal/adapter/dns/rrset`이 RRSet API 위에서 `port.DNSProvider`(값 하나 = 레코드 하나)를 구현하고, 벤더 어댑터는 RRSet 조회·변경(`rrset.Backend`)만 제공합니다.

- **ID:** 이름·타입·값을 base64url로 인코딩한 문자열입니다. 값이 바뀌면 ID도 바뀝니다.
- **TTL:** RRSet의 값들은 TTL을 공유합니다. 값 하나를 만들거나 고치면 같은 RRSet 전체의 TTL이 그 값으로 바뀝니다.
- **Comment(관리 표시):** 같은 존의 레지스트리 TXT 레코드 `_kdd-<타입>.<이름>`(와일드카드는 `_kdd-<타입>-wildcard.<나머지>`)에 값별로 저장합니다. 동기화는 이 값별 관리 표시를 보고 판단하므로, 같은 RRSet에 사람이 넣은 값은 지우지 않습니다. 레지스트리 레코드는 목록에 나오지 않고, 이 이름으로는 레코드를 만들 수 없습니다(409).
- **값 형식:** MX는 `"<우선순위> <호스트>"`, SRV는 `"<우선순위> <가중치> <포트> <대상>"`, TXT는 따옴표 없는 원문입니다. 도메인 끝의 점은 붙이지 않습니다(어댑터가 붙이고 뗍니다).
- 변경은 읽기 → 메모리에서 수정 → 바뀐 RRSet만 쓰기로 처리하며, 한 프로세스 안에서는 순서대로 실행됩니다.

| 벤더 | 패키지 | 적용 방식 | 인증 | 필요한 권한 |
|---|---|---|---|---|
| AWS Route 53 | `route53` | ChangeBatch 한 번으로 원자적 적용 (UPSERT/DELETE) | AWS SDK 기본 체인: 환경 변수, EKS IRSA·Pod Identity, 공유 설정 파일, 인스턴스 역할 | `route53:ListResourceRecordSets`, `route53:ChangeResourceRecordSets` |
| Google Cloud DNS | `google` | Change 한 번으로 원자적 적용 (deletions + additions) | Application Default Credentials: `GOOGLE_APPLICATION_CREDENTIALS`, GKE Workload Identity, 메타데이터 서버 | `roles/dns.admin` 또는 `dns.resourceRecordSets.*`·`dns.changes.create` |
| Azure DNS | `azure` | RRSet마다 PUT/DELETE (원자적이지 않음) | Entra ID 서비스 주체: 클라이언트 비밀 또는 AKS Workload Identity(`AZURE_FEDERATED_TOKEN_FILE`) | DNS Zone의 "DNS Zone Contributor" |

제약:

- Route 53의 별칭(Alias) 레코드와 라우팅 정책(SetIdentifier) 레코드는 다루지 않습니다(목록에서 빠짐).
- Azure DNS의 CNAME RRSet은 값을 하나만 가질 수 있습니다. RRSet을 다시 쓸 때 레코드 집합의 metadata는 유지되지 않습니다. SOA·CAA 등 지원하지 않는 타입은 목록에서 빠집니다.
- 레코드 하나를 바꿀 때마다 존 전체 RRSet 목록을 조회합니다. 아주 큰 존에서는 API 호출량에 주의하세요.
