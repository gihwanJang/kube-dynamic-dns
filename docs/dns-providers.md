# DNS providers

The supported DNS provider adapters (Cloudflare, AWS Route 53, Google Cloud DNS, Azure DNS) and how they work.

## Cloudflare DNS

`internal/adapter/dns/cloudflare` implements `port.DNSProvider` using the Cloudflare API v4. Each client manages a single zone.

| Operation | API |
|---|---|
| List | `GET /zones/{zone}/dns_records?name.exact=&type=&page=&per_page=100` (fetches all pages) |
| Get | `GET /zones/{zone}/dns_records/{id}` |
| Create | `POST /zones/{zone}/dns_records` |
| Update | `PUT /zones/{zone}/dns_records/{id}` (full overwrite) |
| Delete | `DELETE /zones/{zone}/dns_records/{id}` |

- **Authentication:** Uses an API token (`Authorization: Bearer`). The token needs the **Zone → DNS → Edit** permission on the zone. The token is never written to error messages or logs.
- **Errors:** HTTP 404 (for example, code 81044 "Record does not exist") is mapped to `port.ErrNotFound`. Other failures are returned with the Cloudflare error code and message (for example, 81058, identical record already exists).
- **Proxying:** With `CLOUDFLARE_PROXIED=true`, A/AAAA/CNAME records are created as proxied (orange cloud) records and TTL is sent as automatic (`1`). `proxied` is not sent for other types.
  - Note: proxied records return Cloudflare IPs in DNS responses, not the origin IPs. If you are adding and removing origin IPs based on health checks, you usually want `false`.

```go
rec, err := services.DNSRecords.Create(ctx, domain.ProviderRecord{
    Name: "api.example.com", Type: domain.RecordTypeA, Content: "203.0.113.10", TTL: 300,
})
```

## AWS Route 53 · Google Cloud DNS · Azure DNS

Select the provider with `DNS_PROVIDER`. Unlike Cloudflare, these three providers manage records as **name+type sets (RRSets)** and have no per-value IDs or comments. So `internal/adapter/dns/rrset` implements `port.DNSProvider` (one value = one record) on top of the RRSet API, and each provider adapter only supplies RRSet read and write operations (`rrset.Backend`).

- **ID:** A base64url encoding of the name, type, and value. If the value changes, the ID changes too.
- **TTL:** All values in an RRSet share a TTL. Creating or updating one value sets the TTL of the whole RRSet to that value's TTL.
- **Comment (managed marker):** Stored per value in a registry TXT record in the same zone, `_kdd-<type>.<name>` (for wildcards, `_kdd-<type>-wildcard.<rest>`). Sync decides based on these per-value markers, so values that a person added to the same RRSet are never deleted. Registry records do not appear in listings, and records cannot be created with these names (409).
- **Value format:** MX is `"<priority> <host>"`, SRV is `"<priority> <weight> <port> <target>"`, and TXT is the raw text without quotes. Omit the trailing dot on domain names (the adapter adds and strips it).
- Changes are applied as read → modify in memory → write only the changed RRSets, and are serialized within a single process.

| Provider | Package | How changes are applied | Authentication | Required permissions |
|---|---|---|---|---|
| AWS Route 53 | `route53` | Atomically in a single ChangeBatch (UPSERT/DELETE) | AWS SDK default chain: environment variables, EKS IRSA or Pod Identity, shared config files, instance role | `route53:ListResourceRecordSets`, `route53:ChangeResourceRecordSets` |
| Google Cloud DNS | `google` | Atomically in a single Change (deletions + additions) | Application Default Credentials: `GOOGLE_APPLICATION_CREDENTIALS`, GKE Workload Identity, metadata server | `roles/dns.admin`, or `dns.resourceRecordSets.*` and `dns.changes.create` |
| Azure DNS | `azure` | PUT/DELETE per RRSet (not atomic) | Entra ID service principal: client secret or AKS Workload Identity (`AZURE_FEDERATED_TOKEN_FILE`) | "DNS Zone Contributor" on the DNS zone |

Limitations:

- Route 53 alias records and routing policy (SetIdentifier) records are not handled (they are excluded from listings).
- An Azure DNS CNAME RRSet can hold only one value. Record set metadata is not preserved when an RRSet is rewritten. Unsupported types such as SOA and CAA are excluded from listings.
- Every single-record change lists all RRSets in the zone. Watch your API call volume with very large zones.
