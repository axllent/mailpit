-- CREATE api_tokens TABLE
-- Access tokens for the API when accounts are enabled. Only the SHA-256 hash of a token is stored.
CREATE TABLE IF NOT EXISTS {{ tenant "api_tokens" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	Name TEXT NOT NULL,
	Hash TEXT NOT NULL UNIQUE,
	Role TEXT NOT NULL,
	CreatedBy TEXT NOT NULL,
	Created INTEGER NOT NULL,
	Expires INTEGER NOT NULL DEFAULT 0,
	LastUsed INTEGER NOT NULL DEFAULT 0
);
