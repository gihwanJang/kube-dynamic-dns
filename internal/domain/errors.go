package domain

import "errors"

// ErrInvalid는 입력이 도메인 규칙을 어겼을 때 반환되는 오류의 공통 원인이다.
// 유스케이스는 검증 오류를 이 오류로 감싸며, 호출자는 errors.Is(err, domain.ErrInvalid)로 판별한다.
var ErrInvalid = errors.New("invalid input")
