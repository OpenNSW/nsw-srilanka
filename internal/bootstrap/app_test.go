package bootstrap

import (
	"context"
	"testing"

	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/core/platform/profile/company"
	"github.com/OpenNSW/core/platform/server"

	"github.com/OpenNSW/nsw-srilanka/internal/scopes"
)

type stubCHACompanyService struct {
	company.Service
}

func (stubCHACompanyService) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	if id != "adam-pvt-ltd" {
		return nil, company.ErrCompanyNotFound
	}
	return &company.Record{ID: id, Roles: company.Roles{"cha"}}, nil
}

func TestSriLankaScopes(t *testing.T) {
	sc := sriLankaScopes()
	if err := sc.Validate(); err != nil {
		t.Fatalf("sriLankaScopes().Validate() = %v, want nil", err)
	}
	checks := map[string][2]string{
		"AdminRead":              {sc.AdminRead, scopes.ConsignmentAdminRead},
		"AdminWrite":             {sc.AdminWrite, scopes.ConsignmentAdminWrite},
		"CaseRead":               {sc.CaseRead, scopes.ConsignmentRead},
		"StorageInternalWrite":   {sc.StorageInternalWrite, scopes.StorageInternalWrite},
		"TaskRead":               {sc.TaskRead, scopes.TaskRead},
		"TaskWrite":              {sc.TaskWrite, scopes.TaskWrite},
		"WorkflowInject":         {sc.WorkflowInject, scopes.WorkflowInject},
		"ProfileRead":            {sc.ProfileRead, scopes.ProfileRead},
		"CompanyRead":            {sc.CompanyRead, scopes.CompanyRead},
		"StorageRead":            {sc.StorageRead, scopes.StorageRead},
		"StorageWrite":           {sc.StorageWrite, scopes.StorageWrite},
		"PaymentWebhookProcess":  {sc.PaymentWebhookProcess, scopes.PaymentWebhooksProcess},
		"PaymentWebhookValidate": {sc.PaymentWebhookValidate, scopes.PaymentWebhooksValidate},
	}
	for name, pair := range checks {
		if pair[0] != pair[1] {
			t.Errorf("sriLankaScopes().%s = %q, want %q", name, pair[0], pair[1])
		}
	}
}

func TestSriLankaSearchValidators(t *testing.T) {
	validators := sriLankaSearchValidators(server.PluginDeps{Company: stubCHACompanyService{}})
	chaValidator := validators["cha"]
	if chaValidator == nil {
		t.Fatal("expected cha search validator")
	}

	if ok, err := chaValidator.Offers(context.Background(), payloadschema.SearchQuery{Value: "adam-pvt-ltd"}); err != nil || !ok {
		t.Fatalf("cha Offers(adam-pvt-ltd) = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := chaValidator.Offers(context.Background(), payloadschema.SearchQuery{Value: "nobody-ltd"}); err != nil || ok {
		t.Fatalf("cha Offers(nobody-ltd) = (%v, %v), want (false, nil)", ok, err)
	}
}
