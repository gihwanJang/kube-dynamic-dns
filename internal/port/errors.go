package port

import "errors"

// ErrNotFound는 저장소에서 대상을 찾지 못했을 때 반환된다.
// 호출자는 errors.Is(err, port.ErrNotFound)로 판별한다.
var ErrNotFound = errors.New("not found")

// ErrConflict는 고유해야 하는 값(사용자 이름 등)이 이미 있을 때 반환된다.
var ErrConflict = errors.New("already exists")
