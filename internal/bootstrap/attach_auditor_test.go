package bootstrap

import (
	"testing"

	sharedaudit "github.com/OpenNSW/core/shared/audit"
	corestorage "github.com/OpenNSW/core/storage"
)

// Ensures a core/storage Service still satisfies the attachAuditor duck type
// after a storage bump, so bootstrap keeps wiring without a warning.
var _ interface {
	WithAuditor(sharedaudit.Auditor)
} = (*corestorage.Service)(nil)

type attachAuditee struct{ called bool }

func (a *attachAuditee) WithAuditor(sharedaudit.Auditor) { a.called = true }

func TestAttachAuditor(t *testing.T) {
	a := &attachAuditee{}
	if !attachAuditor(a, nil) {
		t.Fatal("attachAuditor = false, want true")
	}
	if !a.called {
		t.Fatal("WithAuditor was not called")
	}
	if attachAuditor(struct{}{}, nil) {
		t.Fatal("attachAuditor on a type without WithAuditor = true, want false")
	}
}
