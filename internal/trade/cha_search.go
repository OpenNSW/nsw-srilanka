package trade

import (
	"context"
	"errors"

	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/core/platform/profile/company"
	chaprofile "github.com/OpenNSW/nsw-srilanka/internal/profile/cha"
)

// CHASearchValidator is the payload schema check's validator of cha search fields: a
// value must be the id of a company holding the CHA role, as the trader portal's cha
// search lists them (GET /api/v1/companies?role=cha) and CHAPersistPlugin requires.
type CHASearchValidator struct {
	companies company.Service
}

// NewCHASearchValidator returns the validator of cha search fields over companies.
func NewCHASearchValidator(companies company.Service) *CHASearchValidator {
	return &CHASearchValidator{companies: companies}
}

// Offers reports whether q's value is the id of a company holding the CHA role.
func (v *CHASearchValidator) Offers(ctx context.Context, q payloadschema.SearchQuery) (bool, error) {
	record, err := v.companies.GetCompanyByID(ctx, q.Value)
	switch {
	case errors.Is(err, company.ErrCompanyNotFound), errors.Is(err, company.ErrInvalidCompanyID):
		return false, nil
	case err != nil:
		return false, err
	}
	return record.HasRole(chaprofile.CompanyRole), nil
}
