package storage

import (
	"database/sql"
	"errors"
	"time"

	"github.com/axllent/mailpit/internal/shortuuid"
)

// APIToken describes an access token for the API. The token itself is not stored.
//
// openapi:model APIToken
type APIToken struct {
	// Database ID
	// example: iAfZVVe2UQfNSG5BAjgYwa
	ID string
	// Name given to the token
	// example: CI pipeline
	Name string
	// What the token may do, either "readonly" or "admin"
	// example: readonly
	Role string
	// Username of the administrator who created the token
	// example: jsmith
	CreatedBy string
	// When the token was created
	Created time.Time
	// When the token expires, null if it does not
	Expires *time.Time
	// When the token was last used (to within a minute), null if it has not been
	LastUsed *time.Time
}

// ErrAPITokenNotFound is returned if there is no such token, or it has expired.
var ErrAPITokenNotFound = errors.New("API token not found")

// lastUsedResolution is how often the last use of a token is recorded.
const lastUsedResolution = time.Minute

// CreateAPIToken stores a new access token by its hash. A zero expires means that it does not expire.
func CreateAPIToken(name, hash, role, createdBy string, expires time.Time) (APIToken, error) {
	t := APIToken{ID: shortuuid.New(), Name: name, Role: role, CreatedBy: createdBy, Created: time.Now()}

	var expiresMS int64
	if !expires.IsZero() {
		t.Expires = &expires
		expiresMS = expires.UnixMilli()
	}

	_, err := db.Exec(`INSERT INTO `+tenant("api_tokens")+` (ID, Name, Hash, Role, CreatedBy, Created, Expires) VALUES(?, ?, ?, ?, ?, ?, ?)`, // #nosec
		t.ID, name, hash, role, createdBy, t.Created.UnixMilli(), expiresMS)

	return t, err
}

// ListAPITokens returns all access tokens, newest first.
func ListAPITokens() ([]APIToken, error) {
	rows, err := db.Query(`SELECT ID, Name, Role, CreatedBy, Created, Expires, LastUsed FROM ` + tenant("api_tokens") + ` ORDER BY Created DESC`) // #nosec
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tokens := []APIToken{}

	for rows.Next() {
		t, err := scanAPIToken(rows.Scan)
		if err != nil {
			return nil, err
		}

		tokens = append(tokens, t)
	}

	return tokens, rows.Err()
}

// GetAPIToken returns the unexpired access token with the hash.
func GetAPIToken(hash string) (APIToken, error) {
	row := db.QueryRow(`SELECT ID, Name, Role, CreatedBy, Created, Expires, LastUsed FROM `+tenant("api_tokens")+` WHERE Hash = ?`, hash) // #nosec

	t, err := scanAPIToken(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrAPITokenNotFound
	}

	if err != nil {
		return t, err
	}

	if t.Expires != nil && !time.Now().Before(*t.Expires) {
		return APIToken{}, ErrAPITokenNotFound
	}

	return t, nil
}

// TouchAPIToken records that a token has been used, unless that was recorded recently.
func TouchAPIToken(t APIToken) error {
	if t.LastUsed != nil && time.Since(*t.LastUsed) < lastUsedResolution {
		return nil
	}

	_, err := db.Exec(`UPDATE `+tenant("api_tokens")+` SET LastUsed = ? WHERE ID = ?`, time.Now().UnixMilli(), t.ID) // #nosec

	return err
}

// DeleteAPIToken revokes an access token.
func DeleteAPIToken(id string) error {
	res, err := db.Exec(`DELETE FROM `+tenant("api_tokens")+` WHERE ID = ?`, id) // #nosec
	if err != nil {
		return err
	}

	n, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if n == 0 {
		return ErrAPITokenNotFound
	}

	return nil
}

func scanAPIToken(scan func(...any) error) (APIToken, error) {
	var t APIToken
	var created, expires, lastUsed float64 // use float64 for rqlite compatibility

	if err := scan(&t.ID, &t.Name, &t.Role, &t.CreatedBy, &created, &expires, &lastUsed); err != nil {
		return t, err
	}

	t.Created = time.UnixMilli(int64(created))

	if expires > 0 {
		e := time.UnixMilli(int64(expires))
		t.Expires = &e
	}

	if lastUsed > 0 {
		u := time.UnixMilli(int64(lastUsed))
		t.LastUsed = &u
	}

	return t, nil
}
