package apiv1

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
)

const (
	maxTokenName = 100
	maxTokenDays = 3650
)

// CreateAPITokenRequest is the request to create an access token.
//
// openapi:model CreateAPITokenRequest
type CreateAPITokenRequest struct {
	// Name to identify the token by, at most 100 characters
	// example: CI pipeline
	Name string
	// Either "readonly" or "admin". Sending and changing anything requires "admin".
	// example: readonly
	Role string
	// Number of days until the token expires, 0 for never
	// example: 90
	ExpiresInDays int
}

// CreatedAPIToken is a new access token.
//
// openapi:model CreatedAPIToken
type CreatedAPIToken struct {
	// The access token, which cannot be shown again
	// example: mpt_0Z4yD5wWkq3mJtW2qZb8c9yqVbq3m5b1Xo2m4c6e8g0
	Token string
	// The stored details of the token
	Details storage.APIToken
}

// adminSession returns the signed in administrator, or writes a 403 response. Access tokens are refused so
// that one which has leaked cannot be used to create more.
func adminSession(w http.ResponseWriter, r *http.Request) (accounts.Identity, bool) {
	identity, ok := accounts.FromContext(r.Context())
	if !ok || identity.Token || identity.Role != accounts.RoleAdmin {
		httpJSONErrorStatus(w, http.StatusForbidden, "Only a signed in administrator can manage access tokens")
		return identity, false
	}

	return identity, true
}

// GetAPITokens lists the access tokens.
func GetAPITokens(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminSession(w, r); !ok {
		return
	}

	tokens, err := storage.ListAPITokens()
	if err != nil {
		httpError(w, err.Error())
		return
	}

	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(tokens); err != nil {
		httpError(w, err.Error())
	}
}

// CreateAPIToken creates an access token.
func CreateAPIToken(w http.ResponseWriter, r *http.Request) {
	identity, ok := adminSession(w, r)
	if !ok {
		return
	}

	// a form (such as in a message being previewed) cannot send this type
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		httpJSONErrorStatus(w, http.StatusUnsupportedMediaType, "The Content-Type must be application/json")
		return
	}

	var data CreateAPITokenRequest
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		httpError(w, err.Error())
		return
	}

	name := strings.TrimSpace(data.Name)
	if name == "" || utf8.RuneCountInString(name) > maxTokenName || strings.ContainsFunc(name, unicode.IsControl) {
		httpError(w, "A name of at most 100 characters is required")
		return
	}

	if !accounts.Role(data.Role).Valid() {
		httpError(w, `The role must be "readonly" or "admin"`)
		return
	}

	if data.ExpiresInDays < 0 || data.ExpiresInDays > maxTokenDays {
		httpError(w, "The expiry must be between 0 (never) and 3650 days")
		return
	}

	var expires time.Time
	if data.ExpiresInDays > 0 {
		expires = time.Now().AddDate(0, 0, data.ExpiresInDays)
	}

	token, hash := accounts.NewToken()

	details, err := storage.CreateAPIToken(name, hash, data.Role, identity.Username, expires)
	if err != nil {
		httpError(w, err.Error())
		return
	}

	logger.Log().Infof("[accounts] %q created the %s access token %q (%s)", identity.Username, data.Role, name, details.ID)

	w.Header().Add("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(CreatedAPIToken{Token: token, Details: details}); err != nil {
		httpError(w, err.Error())
	}
}

// DeleteAPIToken revokes an access token.
func DeleteAPIToken(w http.ResponseWriter, r *http.Request) {
	identity, ok := adminSession(w, r)
	if !ok {
		return
	}

	id := r.PathValue("id")

	if err := storage.DeleteAPIToken(id); err != nil {
		if errors.Is(err, storage.ErrAPITokenNotFound) {
			fourOFour(w)
			return
		}
		httpError(w, err.Error())
		return
	}

	logger.Log().Infof("[accounts] %q revoked the access token %s", identity.Username, id)

	w.Header().Add("Content-Type", "text/plain")
	_, _ = w.Write([]byte("ok"))
}
