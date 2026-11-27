package http

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"kube-dynamic-dns/internal/app"
	"kube-dynamic-dns/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	// sessionCookie는 세션 토큰 쿠키 이름이다 (HttpOnly, SameSite=Strict).
	sessionCookie = "kdd_session"
	// csrfHeader는 쿠키로 인증한 요청이 상태를 바꿀 때 보내야 하는 헤더이다.
	csrfHeader = "X-CSRF-Token"

	ctxUser    = "auth.user"
	ctxSession = "auth.session"
)

// authenticate는 Bearer API 토큰 또는 세션 쿠키로 사용자를 확인한다.
// 쿠키로 인증한 요청이 GET/HEAD/OPTIONS가 아니면 세션의 CSRF 토큰과 X-CSRF-Token 헤더가 같아야 한다.
// 확인한 사용자는 요청 컨텍스트(app.WithActor)에 담겨 권한 확인과 이력 기록에 쓰인다.
func (h *AppHandler) authenticate(c *gin.Context) {
	ctx := c.Request.Context()
	var user *domain.User
	var err error

	if raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); ok {
		user, _, err = h.s.Auth.AuthenticateToken(ctx, raw)
	} else if token, cerr := c.Cookie(sessionCookie); cerr == nil {
		var session *domain.Session
		user, session, err = h.s.Auth.AuthenticateSession(ctx, token)
		if err == nil && !safeMethod(c.Request.Method) &&
			subtle.ConstantTimeCompare([]byte(c.GetHeader(csrfHeader)), []byte(session.CSRFToken)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, errorBody{Error: "missing or invalid " + csrfHeader + " header"})
			return
		}
		c.Set(ctxSession, session)
	} else {
		err = app.ErrUnauthenticated
	}

	if err != nil {
		if statusOf(err, 0) == http.StatusUnauthorized {
			c.Header("WWW-Authenticate", `Bearer realm="kube-dynamic-dns"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, errorBody{Error: "unauthorized"})
			return
		}
		fail(c, err)
		c.Abort()
		return
	}
	c.Set(ctxUser, user)
	c.Request = c.Request.WithContext(app.WithActor(ctx, user))
	c.Next()
}

// requireRole은 사용자 역할이 required 이상인지 확인한다. authenticate 뒤에 와야 한다.
func requireRole(required domain.Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentUser(c).Role.Allows(required) {
			c.AbortWithStatusJSON(http.StatusForbidden, errorBody{Error: "requires role " + string(required) + " or higher"})
			return
		}
		c.Next()
	}
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func currentUser(c *gin.Context) *domain.User {
	return c.MustGet(ctxUser).(*domain.User)
}

// currentSession은 세션 쿠키로 인증한 경우의 세션이다. API 토큰이면 nil.
func currentSession(c *gin.Context) *domain.Session {
	s, _ := c.Get(ctxSession)
	session, _ := s.(*domain.Session)
	return session
}

type loginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionDTO struct {
	User      *domain.User `json:"user"`
	Method    string       `json:"auth_method"`          // session | token
	CSRFToken string       `json:"csrf_token,omitempty"` // 세션일 때만
	ExpiresAt time.Time    `json:"expires_at,omitzero"`  // 세션일 때만
}

// login은 세션 쿠키를 발급한다. 다른 사이트의 폼이 로그인시키지 못하도록 JSON 본문만 받는다.
func (h *AppHandler) login(c *gin.Context) {
	if c.ContentType() != "application/json" {
		c.JSON(http.StatusUnsupportedMediaType, errorBody{Error: "content type must be application/json"})
		return
	}
	var in loginInput
	if !bindJSON(c, &in) {
		return
	}
	res, err := h.s.Auth.Login(c.Request.Context(), in.Username, in.Password)
	if err != nil {
		if statusOf(err, 0) == http.StatusUnauthorized {
			c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid username or password"})
			return
		}
		fail(c, err)
		return
	}
	h.setSessionCookie(c, res.Token, int(h.s.Auth.SessionTTL().Seconds()))
	c.JSON(http.StatusOK, sessionDTO{User: res.User, Method: "session", CSRFToken: res.Session.CSRFToken, ExpiresAt: res.Session.ExpiresAt})
}

func (h *AppHandler) setSessionCookie(c *gin.Context, value string, maxAge int) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(sessionCookie, value, maxAge, "/", "", h.opts.CookieSecure, true)
}

// logout은 세션을 지우고 쿠키를 만료시킨다. API 토큰으로 호출하면 아무것도 하지 않는다.
func (h *AppHandler) logout(c *gin.Context) {
	if currentSession(c) != nil {
		token, _ := c.Cookie(sessionCookie)
		if err := h.s.Auth.Logout(c.Request.Context(), token); err != nil {
			fail(c, err)
			return
		}
		h.setSessionCookie(c, "", -1)
	}
	c.Status(http.StatusNoContent)
}

func (h *AppHandler) me(c *gin.Context) {
	out := sessionDTO{User: currentUser(c), Method: "token"}
	if s := currentSession(c); s != nil {
		out.Method, out.CSRFToken, out.ExpiresAt = "session", s.CSRFToken, s.ExpiresAt
	}
	c.JSON(http.StatusOK, out)
}

type changePasswordInput struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// changePassword는 본인 비밀번호를 바꾼다. 지금 쓰는 세션을 뺀 다른 세션은 모두 끊긴다.
func (h *AppHandler) changePassword(c *gin.Context) {
	var in changePasswordInput
	if !bindJSON(c, &in) {
		return
	}
	keep := ""
	if currentSession(c) != nil {
		keep, _ = c.Cookie(sessionCookie)
	}
	if err := h.s.Auth.ChangePassword(c.Request.Context(), in.CurrentPassword, in.NewPassword, keep); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AppHandler) listTokens(c *gin.Context) {
	tokens, err := h.s.Auth.ListTokens(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, items(tokens))
}

type createTokenInput struct {
	Name      string `json:"name"`
	ExpiresIn string `json:"expires_in"` // Go duration (예: "720h"), 비우면 만료 없음
}

type createdTokenDTO struct {
	Token  *domain.APIToken `json:"token"`
	Secret string           `json:"secret"` // 토큰 원문. 이 응답에서만 볼 수 있다
}

func (h *AppHandler) createToken(c *gin.Context) {
	var in createTokenInput
	if !bindJSON(c, &in) {
		return
	}
	var ttl time.Duration
	if in.ExpiresIn != "" {
		var err error
		if ttl, err = time.ParseDuration(in.ExpiresIn); err != nil {
			badRequest(c, "invalid expires_in: "+err.Error())
			return
		}
	}
	token, secret, err := h.s.Auth.CreateToken(c.Request.Context(), in.Name, ttl)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, createdTokenDTO{Token: token, Secret: secret})
}

func (h *AppHandler) revokeToken(c *gin.Context) {
	id, ok := uuidParam(c, "id")
	if !ok {
		return
	}
	if err := h.s.Auth.RevokeToken(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type createUserInput struct {
	Username string      `json:"username"`
	Password string      `json:"password"`
	Role     domain.Role `json:"role"`
}

type updateUserInput struct {
	Role     *domain.Role `json:"role"`
	Disabled *bool        `json:"disabled"`
	Password *string      `json:"password"`
}

func (h *AppHandler) listUsers(c *gin.Context) {
	users, err := h.s.Users.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, items(users))
}

func (h *AppHandler) createUser(c *gin.Context) {
	var in createUserInput
	if !bindJSON(c, &in) {
		return
	}
	user, err := h.s.Users.Create(c.Request.Context(), in.Username, in.Password, in.Role)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, user)
}

func (h *AppHandler) getUser(c *gin.Context) {
	h.withUserID(c, func(id uuid.UUID) {
		user, err := h.s.Users.Get(c.Request.Context(), id)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, user)
	})
}

func (h *AppHandler) updateUser(c *gin.Context) {
	h.withUserID(c, func(id uuid.UUID) {
		var in updateUserInput
		if !bindJSON(c, &in) {
			return
		}
		user, err := h.s.Users.Update(c.Request.Context(), id, app.UserUpdate{Role: in.Role, Disabled: in.Disabled, Password: in.Password})
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, user)
	})
}

func (h *AppHandler) deleteUser(c *gin.Context) {
	h.withUserID(c, func(id uuid.UUID) {
		if err := h.s.Users.Delete(c.Request.Context(), id); err != nil {
			fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}

func (h *AppHandler) withUserID(c *gin.Context, fn func(uuid.UUID)) {
	if id, ok := uuidParam(c, "id"); ok {
		fn(id)
	}
}
