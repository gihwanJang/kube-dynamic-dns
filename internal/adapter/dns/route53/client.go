// Package route53 implements port.DNSProvider on AWS Route 53.
//
// The API works on RRSets, so this package builds on rrset.Provider (see the rrset package docs for per-value IDs and Comments).
// Each Provider manages a single hosted zone.
//
// Authentication uses the AWS SDK default credential chain: environment variables (AWS_ACCESS_KEY_ID, etc.),
// EKS IRSA (AWS_ROLE_ARN + AWS_WEB_IDENTITY_TOKEN_FILE), EKS Pod Identity, shared config files, and EC2 instance roles.
// Required permissions: route53:ListResourceRecordSets, route53:ChangeResourceRecordSets (on the hosted zone).
//
// Alias records and records with a routing policy (SetIdentifier) are not supported (they are excluded from listings).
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

// defaultRegion is the region used to sign Route 53 (a global service) requests. AWS_REGION takes precedence when set.
const defaultRegion = "us-east-1"

// Config holds the Route 53 settings.
type Config struct {
	HostedZoneID string // e.g. "Z0123456789ABCDEF" (a "/hostedzone/" prefix is allowed)
	BaseURL      string // Defaults to the SDK's default endpoint when empty (for tests and proxies)
}

// Backend is the Route 53 RRSet API.
type Backend struct {
	zoneID string
	api    *route53.Client
}

var _ rrset.Backend = (*Backend)(nil)

// New creates a Route 53 Provider using the default credential chain. It does not call the API at startup.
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

// Apply applies the changes atomically as a single ChangeBatch (UPSERT for create/replace, DELETE for delete).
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

// unescapeName decodes the octal escapes Route 53 uses in names (\052 = '*').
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
