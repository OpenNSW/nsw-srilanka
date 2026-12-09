// Package audit holds TNSW's audit vocabulary: the event and target types of the
// records its own code writes. core/platform/audit writes and enriches the records.
//
// The consignment routes write CONSIGNMENT_EVENT records targeting the CONSIGNMENT.
// A record about one consignment carries its ID as caseID. Every request that reaches
// these routes ends with one record, except a 401, which only the security log keeps.
// A failure record's metadata names the HTTP status and a short error. The admin view
// of a consignment is recorded with the ADMIN actor.
//
// Authenticated SLC Edge deliveries emit CUSTOMS_EVENT records targeting a
// CUSTOMS_DECLARATION or CARGO_DISPATCH_NOTE by its local record ID, with the
// document's case as caseID. Metadata keeps eventType, httpStatus, caseId and available
// edgeId/documentRef values. Success means callback processing was accepted, including
// duplicate deliveries and handled Customs rejections (integrated=false). Unresolved
// documents leave the target and caseID empty; malformed/unknown callbacks use
// CUSTOMS_CALLBACK. Payloads and Customs error descriptions are not copied into these
// audit records. Callback event names are allowlisted (UNKNOWN otherwise);
// callback-controlled edgeId and documentRef values over 128 bytes are omitted without
// changing lookups. A callback held for retry is answered 202, and the record of the
// delivery that started the retry carries heldForRetry. When the retries end, a second
// record on the same target, actor and trace carries retryAttempts and retryOutcome
// (applied, failed, refused or gave_up), with no httpStatus.
package audit
