// Package route53은 AWS Route 53으로 port.DNSProvider를 구현한다.
//
// RRSet 단위 API이므로 rrset.Provider 위에서 동작한다 (값별 ID·Comment는 rrset 패키지 설명 참고).
// 하나의 Provider는 하나의 Hosted Zone을 관리한다.
//
// 인증은 AWS SDK 기본 자격 증명 체인을 쓴다: 환경 변수(AWS_ACCESS_KEY_ID 등),
// EKS IRSA(AWS_ROLE_ARN + AWS_WEB_IDENTITY_TOKEN_FILE), EKS Pod Identity, 공유 설정 파일, EC2 인스턴스 역할.
// 필요한 권한: route53:ListResourceRecordSets, route53:ChangeResourceRecordSets (해당 Hosted Zone).
//
// 별칭(Alias) 레코드와 라우팅 정책(SetIdentifier)이 있는 레코드는 다루지 않는다 (목록에서 빠진다).
package route53

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

// defaultRegion은 Route 53(글로벌 서비스) 요청 서명에 쓰는 리전이다. AWS_REGION이 있으면 그것을 쓴다.
const defaultRegion = "us-east-1"

// Config는 Route 53 설정이다.
type Config struct {
	HostedZoneID string // 예: "Z0123456789ABCDEF" ("/hostedzone/" 접두사가 있어도 된다)
	BaseURL      string // 비우면 SDK 기본 엔드포인트 (테스트·프록시용)
}

// Backend는 Route 53 RRSet API이다.
type Backend struct {
	zoneID string
	api    *route53.Client
}

var _ rrset.Backend = (*Backend)(nil)

// New는 기본 자격 증명 체인으로 Route 53 Provider를 생성한다. 기동 시 API를 호출하지는 않는다.
func New(ctx context.Context, cfg Config) (*rrset.Provider, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithDefaultRegion(defaultRegion))
	if err != nil {
		return nil, fmt.Errorf("route53: load aws config: %w", err)
	}
	api := route53.NewFromConfig(awsCfg, func(o *route53.Options) {
		if cfg.BaseURL != "" {
			o.BaseEndpoint = aws.String(cfg.BaseURL)
		}
	})
	return rrset.New(&Backend{zoneID: strings.TrimPrefix(cfg.HostedZoneID, "/hostedzone/"), api: api}), nil
}

func (b *Backend) List(ctx context.Context) ([]rrset.RRSet, error) {
	var out []rrset.RRSet
	pages := route53.NewListResourceRecordSetsPaginator(b.api, &route53.ListResourceRecordSetsInput{
		HostedZoneId: aws.String(b.zoneID),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("route53 list record sets: %w", err)
		}
		for _, rs := range page.ResourceRecordSets {
			if rs.AliasTarget != nil || rs.SetIdentifier != nil || rs.TTL == nil {
				continue
			}
			typ := domain.RecordType(rs.Type)
			s := rrset.RRSet{Name: rrset.NormalizeName(unescapeName(aws.ToString(rs.Name))), Type: typ, TTL: int(*rs.TTL)}
			for _, rr := range rs.ResourceRecords {
				s.Values = append(s.Values, rrset.FromRData(typ, aws.ToString(rr.Value)))
			}
			out = append(out, s)
		}
	}
	return out, nil
}

// Apply는 변경을 ChangeBatch 하나로 원자적으로 적용한다 (생성·교체는 UPSERT, 삭제는 DELETE).
func (b *Backend) Apply(ctx context.Context, changes []rrset.Change) error {
	batch := &types.ChangeBatch{Comment: aws.String("kube-dynamic-dns")}
	for _, c := range changes {
		if c.New != nil {
			batch.Changes = append(batch.Changes, types.Change{Action: types.ChangeActionUpsert, ResourceRecordSet: toAPI(*c.New)})
		} else {
			batch.Changes = append(batch.Changes, types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: toAPI(*c.Old)})
		}
	}
	_, err := b.api.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(b.zoneID),
		ChangeBatch:  batch,
	})
	if err != nil {
		return fmt.Errorf("route53 change record sets: %w", err)
	}
	return nil
}

func toAPI(s rrset.RRSet) *types.ResourceRecordSet {
	out := &types.ResourceRecordSet{
		Name: aws.String(rrset.FQDN(s.Name)),
		Type: types.RRType(s.Type),
		TTL:  aws.Int64(int64(s.TTL)),
	}
	for _, v := range s.Values {
		out.ResourceRecords = append(out.ResourceRecords, types.ResourceRecord{Value: aws.String(rrset.ToRData(s.Type, v))})
	}
	return out
}

// unescapeName은 Route 53이 이름에 쓰는 8진수 이스케이프(\052 = '*')를 푼다.
func unescapeName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '\\' && i+3 < len(name) {
			if n, err := strconv.ParseUint(name[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(name[i])
	}
	return b.String()
}
