package consignment

import "errors"

var (
	// ErrConsignmentNotFound is returned when a consignment does not exist or the caller does
	// not own it. Callers translate it to a 404 for both, so the response cannot be used to
	// tell an existing consignment from a missing one.
	ErrConsignmentNotFound = errors.New("consignment not found")
	// ErrFlowNotAllowed is returned when a caller asks to start a flow that is not one of the
	// consignment's startable flows (Config.Flows).
	ErrFlowNotAllowed = errors.New("flow cannot be started on a consignment")
)
