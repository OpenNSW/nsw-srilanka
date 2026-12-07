package company

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/OpenNSW/core/pagination"
)

// Record represents a company's persisted profile in the database.
type Record struct {
	ID        string          `gorm:"type:varchar(100);column:id;primaryKey;not null" json:"id"`
	Name      string          `gorm:"type:varchar(255);column:name;not null" json:"name"`
	OUHandle  string          `gorm:"type:varchar(255);column:ou_handle;unique;not null" json:"ouHandle"`
	Roles     Roles           `gorm:"type:text[];column:roles;not null;default:'{}'" json:"roles"`
	Data      json.RawMessage `gorm:"type:jsonb;column:data;not null;default:'{}'" json:"data"`
	CreatedAt time.Time       `gorm:"column:created_at;autoCreateTime" json:"createdAt"`
	UpdatedAt time.Time       `gorm:"column:updated_at;autoUpdateTime" json:"updatedAt"`
}

func (r *Record) TableName() string {
	return "company_records"
}

// HasRole reports whether the company holds role.
func (r *Record) HasRole(role string) bool {
	return slices.Contains(r.Roles, role)
}

// Roles are the roles a company holds, such as a deployment's "cha" for a company that may act
// as a Customs House Agent. The deployment names them. It is stored as a Postgres text[] and
// encodes as a JSON array, never null.
type Roles []string

// Scan reads a text[] column.
func (r *Roles) Scan(src any) error {
	var roles []string
	if err := pgtype.NewMap().SQLScanner(&roles).Scan(src); err != nil {
		return fmt.Errorf("company: reading roles: %w", err)
	}
	if roles == nil {
		roles = []string{}
	}
	*r = roles
	return nil
}

// Value writes r as a text[] literal; nil writes an empty array.
func (r Roles) Value() (driver.Value, error) {
	roles := []string(r)
	if roles == nil {
		roles = []string{}
	}
	b, err := pgtype.NewMap().Encode(pgtype.TextArrayOID, pgtype.TextFormatCode, roles, nil)
	if err != nil {
		return nil, fmt.Errorf("company: writing roles: %w", err)
	}
	return string(b), nil
}

// MarshalJSON encodes r as a JSON array, [] when it is empty.
func (r Roles) MarshalJSON() ([]byte, error) {
	if r == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(r))
}

// errBlankRole is returned for a role that is empty or only spaces.
var errBlankRole = errors.New("company role cannot be empty")

// normalizeRoles returns roles with each role trimmed and duplicates dropped, in their first
// order, and never nil. It refuses a blank role.
func normalizeRoles(roles []string) (Roles, error) {
	out := make(Roles, 0, len(roles))
	for _, role := range roles {
		role = strings.TrimSpace(role)
		if role == "" {
			return nil, errBlankRole
		}
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out, nil
}

// CompanyFieldsUpdate carries optional updates to a company's mutable core fields, for use with
// Service.UpdateCompanyFields. A nil field means "leave unchanged"; a non-nil field's value fully
// replaces the current one.
type CompanyFieldsUpdate struct {
	Name     *string
	OUHandle *string
	Roles    *[]string
}

// ListFilter narrows the set returned by Service.ListCompanies. Nil fields mean "no filter".
type ListFilter struct {
	// Role filters to companies that hold the role when non-empty.
	Role *string
	// Name filters to companies whose name matches a case-insensitive substring when non-empty.
	Name   *string
	Offset *int
	Limit  *int
}

// Summary is the trimmed projection of a company returned by the list endpoint. It carries only
// the fields callers (e.g. the trader-app CHA-company picker) actually consume, so the response
// stays small and the storage shape of Record can evolve independently.
type Summary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Roles Roles  `json:"roles"`
}

// ListResult is the pagination envelope returned by GET /api/v1/companies.
type ListResult = pagination.Page[Summary]
