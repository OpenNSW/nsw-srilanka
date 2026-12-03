package adminattention

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/platform/authn"
)

var adminUser = &authn.Principal{Kind: authn.KindUser, UserID: "admin-1", OUHandle: "ops", Roles: []string{"Admin"}}

func attentionRequest(p *authn.Principal, query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/attention"+query, nil)
	if p != nil {
		r = r.WithContext(authn.ContextWithPrincipal(r.Context(), p))
	}
	return r
}

func TestHandler_GetAttention(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		db, _, ran := newRecordingMockDB(t)
		h := NewHandler(NewService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetAttention(rec, attentionRequest(nil, ""))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Empty(t, *ran)
	})

	for name, query := range map[string]string{
		"offset not a number": "?offset=x",
		"negative offset":     "?offset=-1",
		"limit not a number":  "?limit=x",
		"zero limit":          "?limit=0",
	} {
		t.Run(name, func(t *testing.T) {
			db, _, ran := newRecordingMockDB(t)
			h := NewHandler(NewService(db, emptyArtifactSet(t), nil, false, nil))
			rec := httptest.NewRecorder()
			h.HandleGetAttention(rec, attentionRequest(adminUser, query))
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, *ran, "a bad request reads nothing")
		})
	}

	for name, tc := range map[string]struct {
		query         string
		offset, limit int
	}{
		"default page of 10": {query: "", offset: 0, limit: 10},
		"offset and limit":   {query: "?offset=10&limit=5", offset: 10, limit: 5},
		"limit capped":       {query: "?limit=500", offset: 0, limit: 100},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, _ := newRecordingMockDB(t)
			mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(30))
			mock.ExpectQuery(attentionListQuery).WithArgs(tc.offset, tc.limit).
				WillReturnRows(sqlmock.NewRows(attentionColumns).
					AddRow(ReasonOnHold, "case-1", "task-1", "sltb-blendsheet", 1, heldAt(5), "task-1", nil))

			h := NewHandler(NewService(db, emptyArtifactSet(t), nil, false, nil))
			rec := httptest.NewRecorder()
			h.HandleGetAttention(rec, attentionRequest(adminUser, tc.query))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NoError(t, mock.ExpectationsWereMet())

			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, 30.0, body["total"])
			assert.Equal(t, float64(tc.offset), body["offset"])
			assert.Equal(t, float64(tc.limit), body["limit"])
			assert.Equal(t, []any{map[string]any{
				"reason":   "ON_HOLD",
				"caseId":   "case-1",
				"itemId":   "task-1",
				"taskId":   "task-1",
				"taskName": "sltb-blendsheet",
				"agency":   "SLTB",
				"since":    "2026-11-25T05:00:00Z",
			}}, body["items"])
		})
	}

	t.Run("database error", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		mock.ExpectQuery(attentionCountQuery).WillReturnError(errors.New("connection reset"))
		h := NewHandler(NewService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetAttention(rec, attentionRequest(adminUser, ""))
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), "connection reset", "the cause stays in the logs")
	})

	t.Run("empty list", func(t *testing.T) {
		db, mock, _ := newRecordingMockDB(t)
		mock.ExpectQuery(attentionCountQuery).WillReturnRows(attentionCount(0))
		h := NewHandler(NewService(db, emptyArtifactSet(t), nil, false, nil))
		rec := httptest.NewRecorder()
		h.HandleGetAttention(rec, attentionRequest(adminUser, ""))
		require.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"items":[],"total":0,"offset":0,"limit":10}`, rec.Body.String())
	})
}
