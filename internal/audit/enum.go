package audit

import nswaudit "github.com/OpenNSW/core/platform/audit"

// TNSW's event and target types: the values its audit records are queried by.
const (
	// A case in TNSW is a consignment.
	EventConsignment  nswaudit.EventType  = "CONSIGNMENT_EVENT"
	TargetConsignment nswaudit.TargetType = "CONSIGNMENT"

	EventCustoms          nswaudit.EventType  = "CUSTOMS_EVENT"
	TargetDeclaration     nswaudit.TargetType = "CUSTOMS_DECLARATION"
	TargetDispatchNote    nswaudit.TargetType = "CARGO_DISPATCH_NOTE"
	TargetCustomsCallback nswaudit.TargetType = "CUSTOMS_CALLBACK"
)
