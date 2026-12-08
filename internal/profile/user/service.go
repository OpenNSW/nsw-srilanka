package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// Service defines operations for user profile management.
// It handles database interactions for persisted user records.
type Service interface {
	// GetUser retrieves a user record by the user ID.
	// Returns a user record if found, nil if not found, or an error on failure.
	GetUser(ctx context.Context, id string) (*Record, error)

	// GetOrCreateUser creates or retrieves a user record by idpUserID.
	// Returns the user ID of the created or existing record, or an error on failure.
	// If err is non-nil, the returned user ID will be empty.
	GetOrCreateUser(ctx context.Context, idpUserID, email, phone, ouID, ouHandle string) (string, error)

	// UpdateUserData updates the Data field for an existing user record.
	// The provided data should be valid JSON bytes.
	// Returns ErrUserNotFound if the user does not exist.
	UpdateUserData(ctx context.Context, id string, data []byte) error

	// Health checks if the service can access the database.
	Health(ctx context.Context) error
}

// service implements the Service interface on a *sql.DB.
type service struct {
	db *sql.DB
}

// NewService creates a new user service instance on db.
func NewService(db *sql.DB) Service {
	return &service{db: db}
}

// GetUser retrieves a user record from the database. A NULL phone_number reads as "", and a
// NULL created_at or updated_at as the zero time.
func (s *service) GetUser(ctx context.Context, id string) (*Record, error) {
	if id == "" {
		return nil, ErrInvalidUserID
	}

	var (
		record               Record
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
			slog.Debug("user record not found", "id", id)
			return nil, ErrUserNotFound
		}
		slog.Error("failed to fetch user record", "id", id, "error", err)
		return nil, fmt.Errorf("database query failed: %w", err)
	}
	record.PhoneNumber = phone.String
	record.Data = data
	record.CreatedAt = createdAt.Time
	record.UpdatedAt = updatedAt.Time

	return &record, nil
}

// GetOrCreateUser creates a new user record in the database if one does not exist.
// Returns the existing user ID when a record already exists.
// The Data field is initialized to an empty JSON object for new records.
// When another caller inserts the same idpUserID between the lookup and the insert, the insert
// does nothing and the other caller's user ID is returned.
func (s *service) GetOrCreateUser(ctx context.Context, idpUserID, email, phone, ouID, ouHandle string) (string, error) {
	if idpUserID == "" {
		return "", ErrInvalidUserID
	}

	existingID, err := s.getUserIDByIDP(ctx, idpUserID)
	if err != nil {
		return "", err
	}
	if existingID != nil {
		return *existingID, nil
	}

	userID := uuid.New().String()
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO user_records (id, idp_user_id, email, phone_number, ou_id, ou_handle, data, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, '{}'::jsonb, now(), now())
		ON CONFLICT (idp_user_id) DO NOTHING`,
		userID, idpUserID, email, phone, ouID, ouHandle)
	if err != nil {
		slog.Error("failed to create user record", "id", userID, "error", err)
		return "", fmt.Errorf("database insert failed: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		slog.Error("failed to create user record", "id", userID, "error", err)
		return "", fmt.Errorf("database insert failed: %w", err)
	}
	if inserted == 0 {
		duplicateID, lookupErr := s.getUserIDByIDP(ctx, idpUserID)
		if lookupErr != nil {
			return "", lookupErr
		}
		if duplicateID != nil {
			slog.Debug("user record already exists after insert", "idp_user_id", idpUserID, "user_id", *duplicateID)
			return *duplicateID, nil
		}
		return "", fmt.Errorf("user record insert skipped but existing record not found")
	}

	slog.Debug("user record created", "id", userID, "email", email)
	return userID, nil
}

// UpdateUserData updates the Data field for a user record.
func (s *service) UpdateUserData(ctx context.Context, userID string, data []byte) error {
	if userID == "" {
		return ErrInvalidUserID
	}

	result, err := s.db.ExecContext(ctx,
		`UPDATE user_records SET data = $1, updated_at = now() WHERE id = $2`, data, userID)
	if err != nil {
		slog.Error("failed to update user data", "id", userID, "error", err)
		return fmt.Errorf("database update failed: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		slog.Error("failed to update user data", "id", userID, "error", err)
		return fmt.Errorf("database update failed: %w", err)
	}

	if updated == 0 {
		slog.Debug("user record not found for update", "id", userID)
		return ErrUserNotFound
	}

	slog.Debug("user data updated", "id", userID)
	return nil
}

// getUserIDByIDP checks if a user record exists for the given idpUserID.
// Returns nil, nil if the user does not exist.
func (s *service) getUserIDByIDP(ctx context.Context, idpUserID string) (*string, error) {
	if idpUserID == "" {
		return nil, ErrInvalidUserID
	}

	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM user_records WHERE idp_user_id = $1`, idpUserID).Scan(&id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			slog.Debug("user record not found", "idp_user_id", idpUserID)
			return nil, nil
		}
		slog.Error("failed to fetch user record", "idp_user_id", idpUserID, "error", err)
		return nil, fmt.Errorf("database query failed: %w", err)
	}

	return &id, nil
}

// Health checks if the service can access the database.
func (s *service) Health(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		slog.Error("user service health check failed", "error", err)
		return fmt.Errorf("user service health check failed: %w", err)
	}
	return nil
}
