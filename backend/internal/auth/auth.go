package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cinema-booking/backend/internal/config"
	"cinema-booking/backend/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const userContextKey = "authenticated_user"

type UserWriter interface {
	UpsertUser(context.Context, model.User) error
}

type Manager struct {
	config config.Config
	store  UserWriter
	oauth  *oauth2.Config
}

type claims struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Picture string `json:"picture,omitempty"`
	Role    string `json:"role"`
	jwt.RegisteredClaims
}

func New(cfg config.Config, store UserWriter) *Manager {
	return &Manager{config: cfg, store: store, oauth: &oauth2.Config{
		ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret, RedirectURL: cfg.GoogleRedirectURL,
		Scopes: []string{"openid", "email", "profile"}, Endpoint: google.Endpoint,
	}}
}

func (m *Manager) GoogleLogin(c *gin.Context) {
	if m.config.GoogleClientID == "" || m.config.GoogleClientSecret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Google OAuth is not configured; set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET"})
		return
	}
	state, err := randomToken(32)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start OAuth"})
		return
	}
	m.setCookie(c, "oauth_state", state, 600, true)
	c.Redirect(http.StatusTemporaryRedirect, m.oauth.AuthCodeURL(state, oauth2.AccessTypeOnline))
}

func (m *Manager) GoogleCallback(c *gin.Context) {
	state, err := c.Cookie("oauth_state")
	if err != nil || state == "" || state != c.Query("state") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid OAuth state"})
		return
	}
	token, err := m.oauth.Exchange(c.Request.Context(), c.Query("code"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "OAuth code exchange failed"})
		return
	}
	request, _ := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, "https://openidconnect.googleapis.com/v1/userinfo", nil)
	request.Header.Set("Authorization", "Bearer "+token.AccessToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Google user info request failed"})
		return
	}
	defer response.Body.Close()
	var profile struct {
		Sub, Email, Name, Picture string
		EmailVerified             bool `json:"email_verified"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&profile) != nil || profile.Sub == "" || !profile.EmailVerified {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Google account is not verified"})
		return
	}
	user := model.User{ID: "google:" + profile.Sub, Email: profile.Email, Name: profile.Name, Picture: profile.Picture, Role: m.roleFor(profile.Email)}
	if err := m.store.UpsertUser(c.Request.Context(), user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save user"})
		return
	}
	if err := m.issueSession(c, user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	m.setCookie(c, "oauth_state", "", -1, true)
	c.Redirect(http.StatusTemporaryRedirect, m.config.FrontendURL)
}

func (m *Manager) DevLogin(c *gin.Context) {
	if !m.config.DevAuthEnabled {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var input struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Email == "" {
		input.Email = "demo@example.com"
	}
	role := model.RoleUser
	if strings.EqualFold(input.Role, model.RoleAdmin) {
		role = model.RoleAdmin
	}
	user := model.User{ID: "dev:" + input.Email, Email: input.Email, Name: "Local Demo", Role: role}
	if err := m.store.UpsertUser(c.Request.Context(), user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save user"})
		return
	}
	if err := m.issueSession(c, user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

func (m *Manager) Logout(c *gin.Context) {
	m.setCookie(c, "session", "", -1, true)
	c.Status(http.StatusNoContent)
}

func (m *Manager) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString, _ := c.Cookie("session")
		if tokenString == "" {
			authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
			if strings.HasPrefix(authHeader, "Bearer ") {
				tokenString = strings.TrimPrefix(authHeader, "Bearer ")
			}
		}
		user, err := m.parse(tokenString)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		c.Set(userContextKey, user)
		c.Next()
	}
}

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if CurrentUser(c).Role != model.RoleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin role required"})
			return
		}
		c.Next()
	}
}

func CurrentUser(c *gin.Context) model.User {
	user, _ := c.Get(userContextKey)
	result, _ := user.(model.User)
	return result
}

func (m *Manager) issueSession(c *gin.Context, user model.User) error {
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{Email: user.Email, Name: user.Name, Picture: user.Picture, Role: user.Role, RegisteredClaims: jwt.RegisteredClaims{
		Subject: user.ID, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(12 * time.Hour)), Issuer: "cinema-booking",
	}})
	signed, err := token.SignedString([]byte(m.config.JWTSecret))
	if err != nil {
		return err
	}
	m.setCookie(c, "session", signed, int((12 * time.Hour).Seconds()), true)
	return nil
}

func (m *Manager) parse(raw string) (model.User, error) {
	if raw == "" {
		return model.User{}, errors.New("missing token")
	}
	parsed, err := jwt.ParseWithClaims(raw, &claims{}, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(m.config.JWTSecret), nil
	}, jwt.WithIssuer("cinema-booking"), jwt.WithExpirationRequired())
	if err != nil || !parsed.Valid {
		return model.User{}, errors.New("invalid token")
	}
	c, ok := parsed.Claims.(*claims)
	if !ok {
		return model.User{}, errors.New("invalid claims")
	}
	return model.User{ID: c.Subject, Email: c.Email, Name: c.Name, Picture: c.Picture, Role: c.Role}, nil
}

func (m *Manager) roleFor(email string) string {
	if m.config.AdminEmails[strings.ToLower(email)] {
		return model.RoleAdmin
	}
	return model.RoleUser
}

func (m *Manager) setCookie(c *gin.Context, name, value string, maxAge int, httpOnly bool) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(name, value, maxAge, "/", "", m.config.CookieSecure, httpOnly)
}

func randomToken(size int) (string, error) {
	bytes := make([]byte, size)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}
