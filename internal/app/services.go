package app

// Services is the set of use cases injected into adapters (HTTP, etc.).
type Services struct {
	Records      *RecordService
	Targets      *TargetService
	Associations *AssociationService
	Health       *HealthService
	// DNSRecords is CRUD for DNS provider records. It is nil when no provider is configured.
	DNSRecords *DNSRecordService
	// Sync applies internal records to the DNS provider. It is nil when no provider is configured.
	Sync *SyncService
	// History queries and prunes history.
	History *HistoryService
	// Auth handles login, sessions, and API tokens.
	Auth *AuthService
	// Users manages users.
	Users *UserService
}
