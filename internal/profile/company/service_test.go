package company

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

// fakeStore is an in-memory Store that records what it was asked. err, when set, is what
// every method returns.
type fakeStore struct {
	records   map[string]*Record
	listQuery ListQuery
	items     []Summary
	total     int64
	merged    []byte
	replaced  []byte
	fields    *CompanyFieldsUpdate
	written   *Record
	calls     int
	err       error
}

func newFakeStore() *fakeStore {
	return &fakeStore{records: map[string]*Record{"co-1": {ID: "co-1", OUHandle: "acme"}}}
}

func (f *fakeStore) find(match func(*Record) bool) (*Record, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	for _, r := range f.records {
		if match(r) {
			return r, nil
		}
	}
	return nil, ErrCompanyNotFound
}

func (f *fakeStore) Get(_ context.Context, id string) (*Record, error) {
	return f.find(func(r *Record) bool { return r.ID == id })
}

func (f *fakeStore) GetByOUHandle(_ context.Context, ouHandle string) (*Record, error) {
	return f.find(func(r *Record) bool { return r.OUHandle == ouHandle })
}

func (f *fakeStore) List(_ context.Context, query ListQuery) ([]Summary, int64, error) {
	f.calls++
	f.listQuery = query
	return f.items, f.total, f.err
}

func (f *fakeStore) MergeData(_ context.Context, _ string, data []byte) error {
	f.calls++
	f.merged = data
	return f.err
}

func (f *fakeStore) ReplaceData(_ context.Context, _ string, data []byte) error {
	f.calls++
	f.replaced = data
	return f.err
}

func (f *fakeStore) UpdateFields(_ context.Context, _ string, fields CompanyFieldsUpdate) error {
	f.calls++
	f.fields = &fields
	return f.err
}

func (f *fakeStore) Insert(_ context.Context, record *Record) error {
	f.calls++
	f.written = record
	return f.err
}

func (f *fakeStore) Upsert(_ context.Context, record *Record) error {
	f.calls++
	f.written = record
	return f.err
}

func (f *fakeStore) Ping(context.Context) error { return f.err }

var errStore = errors.New("store failed")

func strPtr(s string) *string { return &s }

func intPtr(i int) *int { return &i }

func TestService_InvalidIDNeverReachesTheStore(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()
	checks := map[string]error{}
	_, checks["GetCompanyByID"] = svc.GetCompanyByID(ctx, "")
	_, checks["GetCompanyByOUHandle"] = svc.GetCompanyByOUHandle(ctx, "")
	checks["UpdateCompany"] = svc.UpdateCompany(ctx, "", map[string]any{"k": "v"})
	checks["UpdateCompanyFields"] = svc.UpdateCompanyFields(ctx, "", CompanyFieldsUpdate{Name: strPtr("X")})
	checks["ReplaceCompanyData"] = svc.ReplaceCompanyData(ctx, "", []byte(`{}`))
	checks["UpsertCompany"] = svc.UpsertCompany(ctx, &Record{Name: "ACME"})
	checks["CreateCompany"] = svc.CreateCompany(ctx, &Record{Name: "ACME"})
	for name, err := range checks {
		if !errors.Is(err, ErrInvalidCompanyID) {
			t.Errorf("%s: expected ErrInvalidCompanyID, got %v", name, err)
		}
	}
	if store.calls != 0 {
		t.Errorf("expected no store calls, got %d", store.calls)
	}
}

func TestService_GetCompany(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()

	if r, err := svc.GetCompanyByID(ctx, "co-1"); err != nil || r.ID != "co-1" {
		t.Fatalf("by ID: got %+v, %v", r, err)
	}
	if r, err := svc.GetCompanyByOUHandle(ctx, "acme"); err != nil || r.ID != "co-1" {
		t.Fatalf("by OU handle: got %+v, %v", r, err)
	}
	if _, err := svc.GetCompanyByID(ctx, "missing"); !errors.Is(err, ErrCompanyNotFound) {
		t.Errorf("expected ErrCompanyNotFound, got %v", err)
	}
	store.err = errStore
	if _, err := svc.GetCompanyByOUHandle(ctx, "acme"); !errors.Is(err, errStore) {
		t.Errorf("expected the store's error, got %v", err)
	}
}

func TestService_ListCompanies(t *testing.T) {
	tests := []struct {
		name   string
		filter ListFilter
		want   ListQuery
	}{
		{name: "defaults", want: ListQuery{Offset: 0, Limit: 50}},
		{name: "trims role and name", filter: ListFilter{Role: strPtr(" cha "), Name: strPtr(" adam ")}, want: ListQuery{Role: "cha", Name: "adam", Limit: 50}},
		{name: "blank role and name match all", filter: ListFilter{Role: strPtr("  "), Name: strPtr("   ")}, want: ListQuery{Limit: 50}},
		{name: "page", filter: ListFilter{Offset: intPtr(10), Limit: intPtr(5)}, want: ListQuery{Offset: 10, Limit: 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			store.items = []Summary{{ID: "adam"}}
			store.total = 7
			result, err := NewService(store).ListCompanies(context.Background(), tt.filter)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if store.listQuery != tt.want {
				t.Errorf("store asked for %+v, want %+v", store.listQuery, tt.want)
			}
			if result.Total != 7 || len(result.Items) != 1 || result.Offset != tt.want.Offset || result.Limit != tt.want.Limit {
				t.Errorf("unexpected page: %+v", result)
			}
		})
	}
}

func TestService_ListCompanies_StoreError(t *testing.T) {
	store := newFakeStore()
	store.err = errStore
	if _, err := NewService(store).ListCompanies(context.Background(), ListFilter{}); !errors.Is(err, errStore) {
		t.Fatalf("expected the store's error, got %v", err)
	}
}

func TestService_UpdateCompany(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()

	if err := svc.UpdateCompany(ctx, "co-1", nil); err != nil || store.calls != 0 {
		t.Fatalf("expected empty data to do nothing, got %v after %d calls", err, store.calls)
	}
	if err := svc.UpdateCompany(ctx, "co-1", map[string]any{"bad": math.NaN()}); err == nil || store.calls != 0 {
		t.Fatalf("expected a marshal error before the store, got %v after %d calls", err, store.calls)
	}
	if err := svc.UpdateCompany(ctx, "co-1", map[string]any{"k": "v"}); err != nil || string(store.merged) != `{"k":"v"}` {
		t.Fatalf("expected {\"k\":\"v\"} merged, got %s, %v", store.merged, err)
	}
	store.err = ErrCompanyNotFound
	if err := svc.UpdateCompany(ctx, "co-1", map[string]any{"k": "v"}); !errors.Is(err, ErrCompanyNotFound) {
		t.Errorf("expected ErrCompanyNotFound, got %v", err)
	}
}

func TestService_UpdateCompanyFields_Refused(t *testing.T) {
	tests := []struct {
		name    string
		fields  CompanyFieldsUpdate
		wantErr error
	}{
		{name: "blank name", fields: CompanyFieldsUpdate{Name: strPtr("  ")}},
		{name: "blank OU handle", fields: CompanyFieldsUpdate{OUHandle: strPtr(" ")}},
		{name: "blank role", fields: CompanyFieldsUpdate{Roles: &[]string{"cha", " "}}, wantErr: ErrBlankRole},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			err := NewService(store).UpdateCompanyFields(context.Background(), "co-1", tt.fields)
			if err == nil || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) || store.calls != 0 {
				t.Fatalf("expected a refusal before the store, got %v after %d calls", err, store.calls)
			}
		})
	}
}

func TestService_UpdateCompanyFields(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()

	if err := svc.UpdateCompanyFields(ctx, "co-1", CompanyFieldsUpdate{}); err != nil || store.calls != 0 {
		t.Fatalf("expected no fields to do nothing, got %v after %d calls", err, store.calls)
	}
	err := svc.UpdateCompanyFields(ctx, "co-1", CompanyFieldsUpdate{Name: strPtr("ACME"), Roles: &[]string{" cha", "cha", "forwarder"}})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if *store.fields.Name != "ACME" || !slices.Equal(*store.fields.Roles, []string{"cha", "forwarder"}) {
		t.Errorf("expected cleaned-up roles, got %+v", *store.fields.Roles)
	}
	if err := svc.UpdateCompanyFields(ctx, "co-1", CompanyFieldsUpdate{Roles: &[]string{}}); err != nil || len(*store.fields.Roles) != 0 {
		t.Errorf("expected roles cleared, got %v, %v", *store.fields.Roles, err)
	}
	store.err = ErrOUHandleConflict
	if err := svc.UpdateCompanyFields(ctx, "co-1", CompanyFieldsUpdate{OUHandle: strPtr("taken")}); !errors.Is(err, ErrOUHandleConflict) {
		t.Errorf("expected ErrOUHandleConflict, got %v", err)
	}
}

func TestService_ReplaceCompanyData(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()

	for _, bad := range []string{`not json`, `[1]`, `null`} {
		if err := svc.ReplaceCompanyData(ctx, "co-1", []byte(bad)); err == nil {
			t.Errorf("expected %s to be refused", bad)
		}
	}
	if store.calls != 0 {
		t.Fatalf("expected refusals before the store, got %d calls", store.calls)
	}
	if err := svc.ReplaceCompanyData(ctx, "co-1", nil); err != nil || string(store.replaced) != `{}` {
		t.Fatalf("expected empty data to write {}, got %s, %v", store.replaced, err)
	}
	if err := svc.ReplaceCompanyData(ctx, "co-1", []byte(`{"k":"v"}`)); err != nil || string(store.replaced) != `{"k":"v"}` {
		t.Fatalf("expected the data written, got %s, %v", store.replaced, err)
	}
	store.err = errStore
	if err := svc.ReplaceCompanyData(ctx, "co-1", []byte(`{}`)); !errors.Is(err, errStore) {
		t.Errorf("expected the store's error, got %v", err)
	}
}

func TestService_Writes(t *testing.T) {
	writes := map[string]func(Service, *Record) error{
		"create": func(s Service, r *Record) error { return s.CreateCompany(context.Background(), r) },
		"upsert": func(s Service, r *Record) error { return s.UpsertCompany(context.Background(), r) },
	}
	for name, write := range writes {
		t.Run(name+" fills defaults", func(t *testing.T) {
			store := newFakeStore()
			if err := write(NewService(store), &Record{ID: "co-2", Name: "ACME"}); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			got := store.written
			if got.OUHandle != "co-2" || string(got.Data) != `{}` || got.Roles == nil || len(got.Roles) != 0 {
				t.Errorf("expected OU handle, data and roles defaulted, got %+v", got)
			}
		})
		t.Run(name+" cleans up roles", func(t *testing.T) {
			store := newFakeStore()
			if err := write(NewService(store), &Record{ID: "co-2", Name: "ACME", Roles: Roles{"cha ", "forwarder", "cha"}}); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !slices.Equal(store.written.Roles, Roles{"cha", "forwarder"}) {
				t.Errorf("expected cleaned-up roles, got %v", store.written.Roles)
			}
		})
		t.Run(name+" refusals", func(t *testing.T) {
			store := newFakeStore()
			svc := NewService(store)
			if err := write(svc, &Record{ID: "co-2"}); err == nil {
				t.Error("expected a missing name to be refused")
			}
			if err := write(svc, &Record{ID: "co-2", Name: "ACME", Roles: Roles{" "}}); !errors.Is(err, ErrBlankRole) {
				t.Errorf("expected ErrBlankRole, got %v", err)
			}
			if store.calls != 0 {
				t.Errorf("expected no store calls, got %d", store.calls)
			}
		})
		t.Run(name+" store error", func(t *testing.T) {
			store := newFakeStore()
			store.err = ErrOUHandleConflict
			if err := write(NewService(store), &Record{ID: "co-2", Name: "ACME"}); !errors.Is(err, ErrOUHandleConflict) {
				t.Errorf("expected the store's error, got %v", err)
			}
		})
	}
}

func TestService_Health(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	if err := svc.Health(context.Background()); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	store.err = errStore
	if err := svc.Health(context.Background()); !errors.Is(err, errStore) {
		t.Errorf("expected the store's error, got %v", err)
	}
}
