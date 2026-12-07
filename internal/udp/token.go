package udp

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Validator checks a login token and returns its expiry time.
type Validator func(ctx context.Context, token string) (time.Time, error)

// JWTValidator applies the same rules as internal/auth: HS256, issuer
// "mangahub", mandatory expiry, and a user that still exists.
func JWTValidator(db *sql.DB, secret string) Validator {
	key := []byte(secret)
	return func(ctx context.Context, raw string) (time.Time, error) {
		claims := new(jwt.RegisteredClaims)
		parsed, err := jwt.ParseWithClaims(raw, claims,
			func(*jwt.Token) (any, error) { return key, nil },
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithIssuer("mangahub"),
			jwt.WithExpirationRequired(),
		)
		if err != nil || !parsed.Valid {
			return time.Time{}, errors.New("invalid token")
		}
		id, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || id <= 0 {
			return time.Time{}, errors.New("invalid token subject")
		}
		var exists int
		if err := db.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", id).Scan(&exists); err != nil {
			return time.Time{}, errors.New("user unavailable")
		}
		return claims.ExpiresAt.Time, nil
	}
}
