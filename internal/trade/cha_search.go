package trade

import (
	"context"
	"errors"

	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
)

// CHASearchValidator returns the payload schema check's validator of CHA search
// fields: a value must be the id of a company enabled as a CHA, as the trader
// portal's cha search lists them (GET /api/v1/companies?has_cha=true) and
// CHAPersistPlugin requires.
func CHASearchValidator(companies company.Service) payloadschema.SearchValidator {
	return func(ctx context.Context, _ map[string]any, value string) (bool, error) {
		record, err := companies.GetCompanyByID(ctx, value)
		switch {
		case errors.Is(err, company.ErrCompanyNotFound), errors.Is(err, company.ErrInvalidCompanyID):
			return false, nil
		case err != nil:
			return false, err
		}
		return record.HasCHA, nil
	}
}
