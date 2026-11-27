package app

// Services는 어댑터(HTTP 등)에 주입하는 유스케이스 묶음이다.
type Services struct {
	Records      *RecordService
	Targets      *TargetService
	Associations *AssociationService
	Health       *HealthService
	// DNSRecords는 DNS 벤더 레코드 CRUD이다. 벤더 설정이 없으면 nil이다.
	DNSRecords *DNSRecordService
	// Sync는 내부 레코드를 DNS 벤더에 반영한다. 벤더 설정이 없으면 nil이다.
	Sync *SyncService
	// History는 이력 조회·정리이다.
	History *HistoryService
	// Auth는 로그인·세션·API 토큰이다.
	Auth *AuthService
	// Users는 사용자 관리이다.
	Users *UserService
}
