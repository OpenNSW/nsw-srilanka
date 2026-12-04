package audit

import "testing"

// The values are what deployed audit queries filter on, so none may change.
func TestVocabularyValues(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{string(EventConsignment), "CONSIGNMENT_EVENT"},
		{string(TargetConsignment), "CONSIGNMENT"},
		{string(EventCustoms), "CUSTOMS_EVENT"},
		{string(TargetDeclaration), "CUSTOMS_DECLARATION"},
		{string(TargetDispatchNote), "CARGO_DISPATCH_NOTE"},
		{string(TargetCustomsCallback), "CUSTOMS_CALLBACK"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}
