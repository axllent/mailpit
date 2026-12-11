package accounts

import "strings"

// TokenPrefix starts every access token, so that one can be recognised (eg: by a secret scanner).
const TokenPrefix = "mpt_"

// NewToken returns a new access token, and the hash of it to be stored. The token itself is not kept.
func NewToken() (token, tokenHash string) {
	token = TokenPrefix + randomString()

	return token, hash(token)
}

// HashToken returns the hash under which a token is stored, and whether the string looks like a token at all.
func HashToken(token string) (string, bool) {
	if !strings.HasPrefix(token, TokenPrefix) || len(token) > 128 {
		return "", false
	}

	return hash(token), true
}
