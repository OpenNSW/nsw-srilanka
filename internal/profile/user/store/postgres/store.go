// Package postgres is the PostgreSQL user.Store, on the user_records table. The deployment
// creates that table; this package only reads and writes it.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/OpenNSW/nsw-srilanka/internal/profile/user"
)

// Store is a user.Store on a PostgreSQL database.
type Store struct {
	db *sql.DB
}

var _ user.Store = (*Store)(nil)

// New returns a Store on db.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// Get returns the user with id, or user.ErrUserNotFound. A NULL phone_number reads as "", and
// a NULL created_at or updated_at as the zero time.
func (s *Store) Get(ctx context.Context, id string) (*user.Record, error) {
	var (
		record               user.Record
		phone                sql.NullString
		data                 []byte
		createdAt, updatedAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, idp_user_id, email, phone_number, ou_id, ou_handle, data, created_at, updated_at
		FROM user_records WHERE id = $1`, id,
	).Scan(&record.ID, &record.IDPUserID, &record.Email, &phone, &record.OUID, &record.OUHandle, &data, &createdAt, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, user.ErrUserNotFound
		}
		return nil, fmt.Errorf("database query failed: %w", err)
	}
	record.PhoneNumber = phone.String
	record.Data = data
	record.CreatedAt = createdAt.Time
	record.UpdatedAt = updatedAt.Time
	return &record, nil
}

// FindIDByIDPUserID returns the record ID of the user the identity provider knows as
// idpUserID, and false when there is none.
func (s *Store) FindIDByIDPUserID(ctx context.Context, idpUserID string) (string, bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM user_records WHERE idp_user_id = $1`, idpUserID).Scan(&id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("database query failed: %w", err)
	}
	return id, true, nil
}

// InsertIfAbsent adds record unless a user with its IDPUserID exists, and reports whether it
// added it.
func (s *Store) InsertIfAbsent(ctx context.Context, record *user.Record) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO user_records (id, idp_user_id, email, phone_number, ou_id, ou_handle, data, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())
		ON CONFLICT (idp_user_id) DO NOTHING`,
		record.ID, record.IDPUserID, record.Email, record.PhoneNumber, record.OUID, record.OUHandle, []byte(record.Data))
	if err != nil {
		return false, fmt.Errorf("database insert failed: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("database insert failed: %w", err)
	}
	return inserted > 0, nil
}

// UpdateData replaces the data of the user with id and sets its updated_at, or returns
// user.ErrUserNotFound.
func (s *Store) UpdateData(ctx context.Context, id string, data []byte) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE user_records SET data = $1, updated_at = now() WHERE id = $2`, data, id)
	if err != nil {
		return fmt.Errorf("database update failed: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("database update failed: %w", err)
	}
	if updated == 0 {
		return user.ErrUserNotFound
	}
	return nil
}

// Ping checks that the database can be reached.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}
