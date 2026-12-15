package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/OpenNSW/core/taskflow/plugins"
	"github.com/OpenNSW/core/taskflow/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/nsw-srilanka/internal/consignment"
)

// chaCompanies answers GetCompanyByID with one CHA-enabled company, whose data holds a TIN and
// an SLPA CMS key.
type chaCompanies struct {
	company.Service
}

func (chaCompanies) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	return &company.Record{ID: id, OUHandle: id + "-ou", Roles: company.Roles{"forwarder", "cha"},
		Data: json.RawMessage(`{"tin_no": "134256789", "slpacmsuser_key": "secret-slpa-key"}`)}, nil
}

// formFields are the data fields the agency forms read, as tnsw/trade/1b-persist_cha lists them.
var formFields = []string{"tin_no", "tel", "contact_email", "address"}

// assignment is one AssignCHA call.
type assignment struct {
	consignmentID, chaCompanyID, chaOUHandle, name string
}

// fakeAssigner records each AssignCHA call and answers it with err.
type fakeAssigner struct {
	calls []assignment
	err   error
}

func (f *fakeAssigner) AssignCHA(_ context.Context, consignmentID, chaCompanyID, chaOUHandle, name string) error {
	f.calls = append(f.calls, assignment{consignmentID, chaCompanyID, chaOUHandle, name})
	return f.err
}

func newCHAPersist() (*CHAPersistPlugin, *fakeAssigner) {
	consignments := &fakeAssigner{}
	return NewCHAPersistPlugin(consignments, chaCompanies{}), consignments
}

// pluginContext is a CHA-selection task of consignment C1, running in a flow whose own
// workflow ID is not the consignment's.
func pluginContext(inputs map[string]any) plugins.PluginContext {
	return plugins.PluginContext{
		Context: context.Background(),
		Record:  &store.TaskRecord{ParentWorkflowID: "C1:aux:u1", CaseID: "C1"},
		Inputs:  inputs,
	}
}

// The CHA is recorded on the task's case, as the chosen company's OU, with the name the
// trader gave the consignment.
func TestCHAPersistAssignsTheCHA(t *testing.T) {
	p, consignments := newCHAPersist()

	err := p.Execute(pluginContext(map[string]any{"cha_company_id": "cha-1", "consignment_name": "Tea to Rotterdam"}), nil)

	require.NoError(t, err)
	assert.Equal(t, []assignment{{"C1", "cha-1", "cha-1-ou", "Tea to Rotterdam"}}, consignments.calls)
}

// A blank name is passed on as no name, which leaves the consignment's name alone.
func TestCHAPersistWithoutName(t *testing.T) {
	p, consignments := newCHAPersist()

	require.NoError(t, p.Execute(pluginContext(map[string]any{"cha_company_id": "cha-1", "consignment_name": "  "}), nil))
	assert.Equal(t, []assignment{{"C1", "cha-1", "cha-1-ou", ""}}, consignments.calls)
}

func TestCHAPersistRefusesANameOverTheLimit(t *testing.T) {
	p, consignments := newCHAPersist()
	name := string(make([]rune, 256))

	err := p.Execute(pluginContext(map[string]any{"cha_company_id": "cha-1", "consignment_name": name}), nil)

	require.ErrorContains(t, err, "exceeds maximum length")
	errType, ok := plugins.PermanentType(err)
	require.True(t, ok)
	assert.Equal(t, plugins.ErrorTypeInput, errType)
	assert.Empty(t, consignments.calls)
}

// A consignment that does not exist fails the step for good, as bad input.
func TestCHAPersistUnknownConsignment(t *testing.T) {
	p, consignments := newCHAPersist()
	consignments.err = fmt.Errorf(`consignment "C1": %w`, consignment.ErrConsignmentNotFound)

	ctx := pluginContext(map[string]any{"cha_company_id": "cha-1"})
	err := p.Execute(ctx, nil)

	require.ErrorIs(t, err, consignment.ErrConsignmentNotFound)
	errType, ok := plugins.PermanentType(err)
	require.True(t, ok, "a missing consignment should fail the step for good")
	assert.Equal(t, plugins.ErrorTypeInput, errType)
	assert.NotContains(t, ctx.Record.Data, "cha")
}

// Any other failed write is returned as it is, so the step is retried, and emits nothing.
func TestCHAPersistEmitsNothingWhenTheWriteFails(t *testing.T) {
	p, consignments := newCHAPersist()
	consignments.err = sql.ErrConnDone

	ctx := pluginContext(map[string]any{"cha_company_id": "cha-1"})
	err := p.Execute(ctx, nil)

	require.ErrorIs(t, err, sql.ErrConnDone)
	_, permanent := plugins.PermanentType(err)
	assert.False(t, permanent, "a failed write should be retried")
	assert.NotContains(t, ctx.Record.Data, "cha")
}

func TestCHAPersistRequiresTheCaseID(t *testing.T) {
	p, consignments := newCHAPersist()
	ctx := pluginContext(map[string]any{"cha_company_id": "cha-1"})
	ctx.Record.CaseID = ""

	err := p.Execute(ctx, nil)

	require.ErrorContains(t, err, "case id is empty")
	assert.Empty(t, consignments.calls)
}

func TestNewCHAPersistPluginRefusesMissingDependencies(t *testing.T) {
	assert.PanicsWithValue(t, "consignments is nil", func() { NewCHAPersistPlugin(nil, chaCompanies{}) })
	assert.PanicsWithValue(t, "companyService is nil", func() { NewCHAPersistPlugin(&fakeAssigner{}, nil) })
}

func TestCHASeedKeepsOnlyTheDetailsAnAgencyFormReads(t *testing.T) {
	record := &company.Record{
		ID:   "cha-1",
		Name: "CHA ONE PVT LTD",
		Data: json.RawMessage(`{
			"br_no": "PV-1",
			"tin_no": "134256789",
			"tel": "+94112345010",
			"contact_email": "info@cha-one.lk",
			"address": "No. 1, Main Street, Colombo 01",
			"slpacmsuser_key": "secret-slpa-key",
			"agencies": {"cda": {"registration_number": "0002"}}
		}`),
	}

	seed, err := chaSeed(record, formFields)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"id":   "cha-1",
		"name": "CHA ONE PVT LTD",
		"data": map[string]any{
			"tin_no":        "134256789",
			"tel":           "+94112345010",
			"contact_email": "info@cha-one.lk",
			"address":       "No. 1, Main Street, Colombo 01",
		},
	}, seed)
}

func TestCHASeedCopiesOnlyTheListedFields(t *testing.T) {
	record := &company.Record{ID: "cha-1", Name: "CHA ONE", Data: json.RawMessage(
		`{"tin_no": "134256789", "vat_no": "VAT-1", "agencies": {"cda": {}}, "slpacmsuser_key": "secret"}`)}

	t.Run("none listed", func(t *testing.T) {
		seed, err := chaSeed(record, nil)
		require.NoError(t, err)

		assert.Equal(t, map[string]any{"id": "cha-1", "name": "CHA ONE", "data": map[string]any{}}, seed)
	})
	t.Run("a field a flow added", func(t *testing.T) {
		seed, err := chaSeed(record, []string{"tin_no", "vat_no"})
		require.NoError(t, err)

		assert.Equal(t, map[string]any{"tin_no": "134256789", "vat_no": "VAT-1"}, seed["data"])
	})
	t.Run("a field that isn't a string", func(t *testing.T) {
		seed, err := chaSeed(record, []string{"agencies"})
		require.NoError(t, err)

		assert.Empty(t, seed["data"])
	})
}

func TestCHASeedLeavesOutMissingAndBlankDetails(t *testing.T) {
	seed, err := chaSeed(&company.Record{ID: "cha-1", Name: "CHA ONE", Data: json.RawMessage(
		`{"tin_no": "", "address": "   ", "contact_email": "\t\n", "tel": "0112345010"}`)}, formFields)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{"tel": "0112345010"}, seed["data"])
}

func TestCHASeedWithoutData(t *testing.T) {
	cases := map[string]json.RawMessage{"no data": nil, "empty object": json.RawMessage(`{}`)}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			seed, err := chaSeed(&company.Record{ID: "cha-1", Name: "CHA ONE", Data: data}, formFields)
			require.NoError(t, err)

			assert.Equal(t, "cha-1", seed["id"])
			assert.Empty(t, seed["data"])
		})
	}
}

func TestCHASeedRejectsUnreadableData(t *testing.T) {
	for _, data := range []json.RawMessage{
		json.RawMessage(`not json`), json.RawMessage(`[]`), json.RawMessage(`"x"`), json.RawMessage(`null`),
	} {
		_, err := chaSeed(&company.Record{ID: "cha-1", Name: "CHA ONE", Data: data}, formFields)

		assert.Error(t, err, "data %q", data)
	}
}

// unreadableCHA answers GetCompanyByID with a CHA-enabled company whose data isn't an object.
type unreadableCHA struct {
	company.Service
}

func (unreadableCHA) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	return &company.Record{ID: id, OUHandle: id + "-ou", Roles: company.Roles{"cha"}, Data: json.RawMessage(`[]`)}, nil
}

// notCHACompanies answers GetCompanyByID with a company that holds roles, but not the cha role.
type notCHACompanies struct {
	company.Service
}

func (notCHACompanies) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	return &company.Record{ID: id, OUHandle: id + "-ou", Roles: company.Roles{"forwarder"}, Data: json.RawMessage(`{}`)}, nil
}

func TestCHAPersistRefusesACompanyWithoutTheCHARole(t *testing.T) {
	p, consignments := newCHAPersist()
	p.companyService = notCHACompanies{}

	ctx := pluginContext(map[string]any{"cha_company_id": "co-1"})
	err := p.Execute(ctx, nil)

	require.ErrorContains(t, err, `cha_persist: company "co-1" is not enabled as a CHA`)
	errType, ok := plugins.PermanentType(err)
	require.True(t, ok, "a company without the cha role should fail the step for good")
	assert.Equal(t, plugins.ErrorTypeInput, errType)
	assert.NotContains(t, ctx.Record.Data, "cha")
	assert.Empty(t, consignments.calls)
}

func TestCHAPersistFailsOnUnreadableDataBeforeWriting(t *testing.T) {
	p, consignments := newCHAPersist()
	p.companyService = unreadableCHA{}

	ctx := pluginContext(map[string]any{"cha_company_id": "cha-1", "consignment_name": "Tea to Rotterdam"})
	err := p.Execute(ctx, nil)

	require.ErrorContains(t, err, `cha_persist: CHA company "cha-1": data is not a JSON object`)
	assert.NotContains(t, ctx.Record.Data, "cha")
	assert.Empty(t, consignments.calls)
}

func TestCHAPersistEmitsTheConfiguredDetails(t *testing.T) {
	cases := map[string]struct {
		config json.RawMessage
		data   map[string]any
	}{
		"fields listed":    {json.RawMessage(`{"cha_data_fields": ["tin_no", "tel"]}`), map[string]any{"tin_no": "134256789"}},
		"no config":        {nil, map[string]any{}},
		"empty config":     {json.RawMessage(`{}`), map[string]any{}},
		"null config":      {json.RawMessage(`null`), map[string]any{}},
		"empty field list": {json.RawMessage(`{"cha_data_fields": []}`), map[string]any{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := newCHAPersist()

			ctx := pluginContext(map[string]any{"cha_company_id": "cha-1"})
			require.NoError(t, p.Execute(ctx, tc.config))

			cha, ok := ctx.Record.Data["cha"].(map[string]any)
			require.True(t, ok, "the task should output the CHA's details")
			assert.Equal(t, "cha-1", cha["id"])
			assert.Equal(t, tc.data, cha["data"])
		})
	}
}

func TestCHAPersistRejectsAnInvalidConfigBeforeAnything(t *testing.T) {
	for _, config := range []json.RawMessage{
		json.RawMessage(`{"cha_data_fields": "tin_no"}`),
		json.RawMessage(`{"cha_data_fields": [1]}`),
		json.RawMessage(`{"cha_data_fields": ["tin_no", " "]}`),
		json.RawMessage(`[]`),
	} {
		p, consignments := newCHAPersist()

		ctx := pluginContext(map[string]any{"cha_company_id": "cha-1"})
		err := p.Execute(ctx, config)

		require.ErrorContains(t, err, "cha_persist: invalid plugin config", "config %s", config)
		assert.NotContains(t, ctx.Record.Data, "cha")
		assert.Empty(t, consignments.calls, "config %s", config)
	}
}
