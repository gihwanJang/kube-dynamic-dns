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
	// sessionCookie is the name of the session token cookie (HttpOnly, SameSite=Strict).
	sessionCookie = "kdd_session"
	// csrfHeader is the header a cookie-authenticated request must send when it changes state.
	csrfHeader = "X-CSRF-Token"

	ctxUser    = "auth.user"
	ctxSession = "auth.session"
)

// authenticate identifies the user by a Bearer API token or the session cookie.
// For cookie-authenticated requests other than GET/HEAD/OPTIONS, the X-CSRF-Token header must match the session's CSRF token.
// The identified user is stored in the request context (app.WithActor) for authorization checks and history recording.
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
			respond(c, http.StatusForbidden, codeForbidden, "missing or invalid "+csrfHeader+" header")
			return
		}
		c.Set(ctxSession, session)
	} else {
		err = app.ErrUnauthenticated
	}

	if err != nil {
		if status, _ := classify(err, 0, ""); status == http.StatusUnauthorized {
			c.Header("WWW-Authenticate", `Bearer realm="kube-dynamic-dns"`)
			respond(c, http.StatusUnauthorized, codeUnauthenticated, "unauthorized")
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

// requireRole checks that the user's role is at least required. It must come after authenticate.
func requireRole(required domain.Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentUser(c).Role.Allows(required) {
			respond(c, http.StatusForbidden, codeForbidden, "requires role "+string(required)+" or higher")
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

// currentSession returns the session when the request was authenticated by the session cookie, or nil for an API token.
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
	CSRFToken string       `json:"csrf_token,omitempty"` // Sessions only
	ExpiresAt time.Time    `json:"expires_at,omitzero"`  // Sessions only
}

// login issues a session cookie. It accepts only a JSON body so that forms on other sites cannot log the user in.
func (h *AppHandler) login(c *gin.Context) {
	if c.ContentType() != "application/json" {
		respond(c, http.StatusUnsupportedMediaType, codeUnsupportedMediaType, "content type must be application/json")
		return
	}
	var in loginInput
	if !bindJSON(c, &in) {
		return
	}
	res, err := h.s.Auth.Login(c.Request.Context(), in.Username, in.Password)
	if err != nil {
		if status, _ := classify(err, 0, ""); status == http.StatusUnauthorized {
			respond(c, http.StatusUnauthorized, codeUnauthenticated, "invalid username or password")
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

// logout deletes the session and expires the cookie. It does nothing when called with an API token.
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

// changePassword changes the caller's own password. All other sessions except the current one are terminated.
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

type localeInput struct {
	Locale domain.Locale `json:"locale"`
}

// setLocale saves the caller's preferred UI language ("" clears it) and returns the updated user.
func (h *AppHandler) setLocale(c *gin.Context) {
	var in localeInput
	if !bindJSON(c, &in) {
		return
	}
	user, err := h.s.Auth.SetLocale(c.Request.Context(), in.Locale)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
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
	ExpiresIn string `json:"expires_in"` // Go duration (e.g. "720h"); empty means no expiry
}

type createdTokenDTO struct {
	Token  *domain.APIToken `json:"token"`
	Secret string           `json:"secret"` // Raw token. Only visible in this response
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
