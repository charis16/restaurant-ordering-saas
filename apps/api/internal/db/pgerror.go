package db

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// uniqueViolationCode is PostgreSQL's SQLSTATE for a unique constraint violation.
const uniqueViolationCode = "23505"

// IsUniqueViolation reports whether an error is a PostgreSQL unique constraint
// violation, used to map duplicate keys to a CONFLICT response.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode
}
