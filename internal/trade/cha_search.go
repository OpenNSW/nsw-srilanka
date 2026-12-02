package trade

import (
	"context"
	"errors"

	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/core/platform/profile/company"
	chaprofile "github.com/OpenNSW/nsw-srilanka/internal/profile/cha"
)

// CHASearchValidator returns the payload schema check's validator of CHA search
// fields: a value must be the id of a company holding the CHA role, as the trader
// portal's cha search lists them (GET /api/v1/companies?role=cha) and
// CHAPersistPlugin requires.
func CHASearchValidator(companies company.Service) payloadschema.SearchValidator {
	return func(ctx context.Context, q payloadschema.SearchQuery) (bool, error) {
		record, err := companies.GetCompanyByID(ctx, q.Value)
		switch {
		case errors.Is(err, company.ErrCompanyNotFound), errors.Is(err, company.ErrInvalidCompanyID):
			return false, nil
		case err != nil:
			return false, err
		}
		return record.HasRole(chaprofile.CompanyRole), nil
	}
}
