package exchangerate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/OpenNSW/core/httputil"
	"github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/authn"
)

// The routes the handler serves.
const (
	ListRoute   = "GET /api/v1/admin/exchange-rates"
	UpdateRoute = "PUT /api/v1/admin/exchange-rates"
)

// targetExchangeRates is the audit target of an update: the week's rates, by the day they start.
const targetExchangeRates audit.TargetType = "CUSTOMS_EXCHANGE_RATES"

const errUnauthorized = "unauthorized"

// Handler serves the admin routes that list the exchange rates and replace them with a week's
// new ones, auditing every update.
type Handler struct {
	svc   *Service
	audit audit.Auditor
	// maxRequestBytes caps an update's request body.
	maxRequestBytes int64
}

// NewHandler returns a Handler on svc. A nil auditor records nothing. maxRequestBytes caps an
// update's request body.
func NewHandler(svc *Service, auditor audit.Auditor, maxRequestBytes int64) *Handler {
	return &Handler{svc: svc, audit: auditor, maxRequestBytes: maxRequestBytes}
}

// RateDTO is one currency's current rate, as the list route returns it.
type RateDTO struct {
	CurrencyCode string `json:"currencyCode"`
	// Rate is the LKR value of one unit of the currency, as a decimal string.
	Rate          string    `json:"rate"`
	EffectiveFrom string    `json:"effectiveFrom"`
	EffectiveTo   string    `json:"effectiveTo"`
	SourceURL     string    `json:"sourceUrl"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// ListResponse is the list route's response.
type ListResponse struct {
	Rates []RateDTO `json:"rates"`
}

// ValidationErrorResponse is the 400 response to an update whose rates are not valid.
type ValidationErrorResponse struct {
	Error         string   `json:"error"`
	Problems      []string `json:"problems"`
	CorrelationID string   `json:"correlationId,omitempty"`
}

// AnomaliesResponse is the 409 response to an update held back for its anomalies: the error,
// and the Result's fields beside it.
type AnomaliesResponse struct {
	Error         string `json:"error"`
	CorrelationID string `json:"correlationId,omitempty"`
	Result
}

// HandleList handles GET /api/v1/admin/exchange-rates: the current rates, by currency code.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, ok := authn.FromContext(ctx); !ok {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	rates, err := h.svc.List(ctx)
	if err != nil {
		httputil.InternalServerError(w, r, "failed to list exchange rates", err)
		return
	}
	resp := ListResponse{Rates: make([]RateDTO, 0, len(rates))}
	for _, rate := range rates {
		resp.Rates = append(resp.Rates, RateDTO{
			CurrencyCode:  rate.CurrencyCode,
			Rate:          rate.Rate.String(),
			EffectiveFrom: rate.EffectiveFrom.Format(time.DateOnly),
			EffectiveTo:   rate.EffectiveTo.Format(time.DateOnly),
			SourceURL:     rate.SourceURL,
			UpdatedAt:     rate.UpdatedAt,
		})
	}
	httputil.JSON(w, http.StatusOK, resp)
}

// HandleUpdate handles PUT /api/v1/admin/exchange-rates: it replaces every rate with the week's
// rates in the body, an UpdateRequest. The query flags dryRun=true and force=true are
// Options.DryRun and Options.Force. It responds:
//   - 200 with the Result, when the rates were stored, or on a dry run;
//   - 400 with the problems, when the rates are not valid;
//   - 409 with the Result and its anomalies, when the rates look wrong and were not forced.
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, ok := authn.FromContext(ctx); !ok {
		httputil.Error(w, r, http.StatusUnauthorized, errUnauthorized)
		return
	}
	opts, msg := parseOptions(r)
	if msg != "" {
		httputil.Error(w, r, http.StatusBadRequest, msg)
		return
	}
	var req UpdateRequest
	// DecodeJSON refuses unknown fields: a misspelt key would otherwise be dropped silently.
	// A currency listed twice is refused while decoding (see CurrencyRates), with the same
	// response as the rates' other problems.
	if err := httputil.DecodeJSON(w, r, h.maxRequestBytes, &req); err != nil {
		var verr *ValidationError
		if errors.As(err, &verr) {
			httputil.JSON(w, http.StatusBadRequest, ValidationErrorResponse{
				Error: "invalid exchange rates", Problems: verr.Problems, CorrelationID: httputil.CorrelationID(r),
			})
			return
		}
		httputil.WriteDecodeError(w, r, err)
		return
	}

	result, err := h.svc.Update(ctx, req, opts)
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		h.auditUpdate(ctx, req, opts, result, err)
		httputil.JSON(w, http.StatusBadRequest, ValidationErrorResponse{
			Error: "invalid exchange rates", Problems: verr.Problems, CorrelationID: httputil.CorrelationID(r),
		})
	case errors.Is(err, ErrAnomalies):
		h.auditUpdate(ctx, req, opts, result, err)
		httputil.JSON(w, http.StatusConflict, AnomaliesResponse{
			Error: ErrAnomalies.Error(), CorrelationID: httputil.CorrelationID(r), Result: result,
		})
	case err != nil:
		h.auditUpdate(ctx, req, opts, result, err)
		httputil.InternalServerError(w, r, "failed to update exchange rates", err)
	default:
		h.auditUpdate(ctx, req, opts, result, nil)
		if result.Forced {
			slog.WarnContext(ctx, "exchange rates stored despite anomalies",
				"effectiveFrom", result.EffectiveFrom, "anomalies", anomalyLabels(result.Anomalies))
		}
		httputil.JSON(w, http.StatusOK, result)
	}
}

// parseOptions reads the dryRun and force query flags, each false when absent, or describes
// what is wrong with the query. A flag must be exactly true or false, once, and no other
// parameter is allowed: a misspelt dryRun ignored as unknown would store the rates for real.
//
// The query is parsed with url.ParseQuery rather than r.URL.Query, which drops a pair it can't
// decode without saying so: ?dryRun=%zz would otherwise be no flag at all.
func parseOptions(r *http.Request) (Options, string) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return Options{}, "the query can't be read: " + err.Error()
	}
	names := make([]string, 0, len(query))
	for name := range query {
		names = append(names, name)
	}
	sort.Strings(names)

	var opts Options
	for _, name := range names {
		var dst *bool
		switch name {
		case "dryRun":
			dst = &opts.DryRun
		case "force":
			dst = &opts.Force
		default:
			return Options{}, fmt.Sprintf("unknown query parameter %q; only dryRun and force are allowed", name)
		}
		values := query[name]
		if len(values) != 1 {
			return Options{}, name + " must be given once"
		}
		switch values[0] {
		case "true":
			*dst = true
		case "false":
			*dst = false
		default:
			return Options{}, name + " must be true or false"
		}
	}
	return opts, ""
}

// auditUpdate records an update: a dry run as a read, since it changes nothing, and anything
// else as an update, failed unless the rates were stored.
// It records the rates as sent, each the decimal string the admin gave, so the audit log
// keeps every week's rates after the next week replaces them in the table.
func (h *Handler) auditUpdate(ctx context.Context, req UpdateRequest, opts Options, result Result, err error) {
	if h.audit == nil {
		return
	}
	action := audit.ActionUpdate
	if opts.DryRun {
		action = audit.ActionRead
	}
	metadata := map[string]any{
		"view":          "admin-exchange-rates",
		"dryRun":        opts.DryRun,
		"force":         opts.Force,
		"effectiveFrom": req.EffectiveFrom,
		"effectiveTo":   req.EffectiveTo,
		"sourceUrl":     req.SourceURL,
		"currencies":    len(req.Rates),
		"rates":         map[string]string(req.Rates),
		"applied":       result.Applied,
		"forced":        result.Forced,
	}
	if len(result.Anomalies) > 0 {
		metadata["anomalies"] = anomalyLabels(result.Anomalies)
	}
	if err != nil {
		metadata["error"] = err.Error()
	}
	h.audit.Audit(ctx, audit.Event{
		EventType:  audit.EventCustoms,
		Action:     action,
		TargetType: targetExchangeRates,
		TargetID:   req.EffectiveFrom,
		Failure:    err != nil,
		Metadata:   metadata,
		ActorType:  audit.ActorAdmin,
	})
}

// anomalyLabels names each anomaly as kind:currency, or the kind alone for one about the week.
func anomalyLabels(anomalies []Anomaly) []string {
	labels := make([]string, 0, len(anomalies))
	for _, a := range anomalies {
		label := string(a.Kind)
		if a.CurrencyCode != "" {
			label += ":" + a.CurrencyCode
		}
		labels = append(labels, label)
	}
	return labels
}
