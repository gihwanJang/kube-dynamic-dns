# History

The history feature records record and target changes, health status changes, and DNS syncs.

## History

Events that occur during operation are stored in the `events` table and can be queried.

| Kind (`Kind`) | When | Subject (`Subject`) | Details (`Message` / `Error`) |
|---|---|---|---|
| `record.created` / `record.updated` / `record.deleted` | Record created, updated, or deleted | Record name | Type, TTL, value, list of target IPs |
| `target.created` / `target.deleted` | Target created (only for a new IP) or deleted | IP | Source |
| `target.health_check_changed` | Health check spec changed or removed | IP | Spec summary |
| `target.health_changed` | Health status **change** | IP | `healthy → unhealthy` / failure reason |
| `link.created` / `link.removed` / `link.replaced` | Link changed | Record name | Target IP |
| `dns.created` / `dns.updated` / `dns.deleted` | Change applied to the vendor by sync | `type name value` | Reason for change / failure reason |
| `user.created` / `user.updated` / `user.deleted` | User management | Username | Role, changes (`role viewer → editor`, `disabled=true`, `password reset`) |
| `user.password_changed` | Own password changed | Username | |
| `auth.login` / `auth.login_failed` | Login success or failure | Username | Failure reason (`unknown user`, `wrong password`, `user is disabled`) |
| `token.created` / `token.revoked` | API token issued or revoked | Token name | Owner |

- `SubjectID` holds the record, target, or user UUID, or the vendor record ID, so you can collect the history of a single subject.
- `Actor` is the name of the user who performed the action. It is empty for actions the system performs, such as the periodic job (health check and sync).
- Failed management actions are not recorded. Sync changes are recorded even when they fail (`Error`).

```go
// Recent health status changes for a specific target
events, err := services.History.List(ctx, port.HistoryFilter{
    Kind:      domain.EventHealthChanged,
    SubjectID: targetID.String(),
    Since:     time.Now().Add(-24 * time.Hour),
    Limit:     50,
})
```

- **Querying:** Filter by `Kind`, `SubjectID`, `Actor`, and time range (`Since` inclusive to `Until` exclusive); results are returned newest first. `Limit` defaults to 100, with a maximum of 1000.
- **Retention:** History older than `HISTORY_RETENTION` (default `720h` = 30 days) is deleted by the periodic job. `0` keeps it forever.
