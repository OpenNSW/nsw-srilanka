package consignment

import (
	"context"
	"fmt"

	"github.com/OpenNSW/core/platform/caseparty"
	"gorm.io/gorm"
)

// CHAWriter records the customs house agent (CHA) a consignment's trader chose. It needs
// only the database, so it can be built before the task engine the Service depends on, for
// the workflow step that records the choice.
type CHAWriter struct {
	db *gorm.DB
}

// NewCHAWriter creates a CHAWriter backed by db.
func NewCHAWriter(db *gorm.DB) *CHAWriter {
	if db == nil {
		panic("db is nil")
	}
	return &CHAWriter{db: db}
}

// AssignCHA records the CHA company's OU (chaOUHandle) as consignment consignmentID's "cha"
// party, replacing an earlier one, and names the consignment when name is not empty, in one
// transaction. A consignment that does not exist is ErrConsignmentNotFound, and nothing is
// written.
func (w *CHAWriter) AssignCHA(ctx context.Context, consignmentID, chaCompanyID, chaOUHandle, name string) error {
	return w.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// One statement both names the case, when there is a name, and finds it.
		result := tx.Exec(`UPDATE cases SET name = COALESCE(NULLIF(?, ''), name), updated_at = now() WHERE id = ?`, name, consignmentID)
		if result.Error != nil {
			return fmt.Errorf("update consignment %q: %w", consignmentID, result.Error)
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("consignment %q: %w", consignmentID, ErrConsignmentNotFound)
		}
		// tx.Statement.ConnPool is the transaction's *sql.Tx, so the party commits with the case.
		if err := caseparty.Assign(ctx, tx.Statement.ConnPool, caseparty.Party{
			CaseID: consignmentID,
			Role:   "cha",
			Type:   caseparty.TypeOU,
			ID:     chaOUHandle,
		}); err != nil {
			return err
		}
		// TODO(#1412): remove with the consignments table. A deployment rolled back to a
		// release that reads the CHA company from this column still finds it.
		if err := tx.Exec(`UPDATE consignments SET cha_company_id = ?, updated_at = now() WHERE id = ?`, chaCompanyID, consignmentID).Error; err != nil {
			return fmt.Errorf("update consignment %q: %w", consignmentID, err)
		}
		return nil
	})
}
