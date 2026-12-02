package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/testutil"
	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/catalog"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	"github.com/OpenNSW/core/platform/storage/fileaccess"
	corestorage "github.com/OpenNSW/core/storage"
	"github.com/OpenNSW/core/storage/drivers"
	"github.com/OpenNSW/core/taskflow/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInternalUploadTypesByClient(t *testing.T) {
	cat := &catalog.Catalog{Clients: map[string]string{"npqs": "NPQS_TO_NSW", "cda": "CDA_TO_NSW"}}

	got, err := internalUploadTypesByClient(nswstorage.Config{AllowedInternalUploadTypes: map[string][]string{"npqs": {"text/html"}}}, cat)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"text/html"}; !slices.Equal(got["NPQS_TO_NSW"], want) || len(got) != 1 {
		t.Errorf("types by client = %v, want NPQS_TO_NSW: %v", got, want)
	}

	if got, err := internalUploadTypesByClient(nswstorage.Config{}, cat); err != nil || len(got) != 0 {
		t.Errorf("with none configured: %v, %v, want an empty map", got, err)
	}

	_, err = internalUploadTypesByClient(nswstorage.Config{AllowedInternalUploadTypes: map[string][]string{"nobody": {"text/html"}}}, cat)
	if err == nil || !strings.Contains(err.Error(), `"nobody" is not a client in the catalog`) {
		t.Errorf("an unknown client: %v, want an error naming it", err)
	}

	// A proxy serves no internal upload route, so it reads none.
	proxy := nswstorage.Config{AllowedInternalUploadTypes: map[string][]string{"nobody": {"text/html"}}}
	proxy.Type = nswstorage.TypeProxy
	if got, err := internalUploadTypesByClient(proxy, cat); err != nil || len(got) != 0 {
		t.Errorf("in proxy mode: %v, %v, want an empty map", got, err)
	}
}

func newTestStorageHandler(t *testing.T, auditor nswaudit.Auditor) (*nswstorage.Stack, *fileaccess.Access, *nswstorage.FileHandler) {
	t.Helper()
	cfg := nswstorage.Config{
		Config: corestorage.Config{
			Type: corestorage.TypeLocal,
			Local: drivers.LocalConfig{
				BaseDir:   t.TempDir(),
				PublicURL: "http://storage.test",
				PutSecret: "secret",
			},
			PresignTTLSeconds: 900,
		},
		AllowedUploadTypes: []string{"application/pdf"},
		UploadTypeExtensions: map[string][]string{
			"application/pdf": {".pdf"},
			"text/html":       {".html"},
		},
		InlineTypes:    corestorage.DefaultInlineTypes(),
		MaxUploadBytes: 1 << 20,
		TokenKeyset:    "test:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
	}
	stack, err := nswstorage.New(t.Context(), cfg, nil, nswstorage.WithInternalUploadTypes(map[string][]string{
		"NPQS_TO_NSW": {"text/html"},
	}))
	require.NoError(t, err)
	access, err := newFileAccess(cfg)
	require.NoError(t, err)
	return stack, access, newFileHandler(stack, access, auditor)
}

func TestNewFileHandler_WiresUploadersAndAuditor(t *testing.T) {
	auditor, capture := nswaudit.NewWithCapture()
	stack, access, h := newTestStorageHandler(t, auditor)

	alice := &authn.Principal{Kind: authn.KindUser, IDPUserID: "alice"}
	agency := &authn.Principal{Kind: authn.KindClient, ClientID: "NPQS_TO_NSW"}

	withPrincipal := func(req *http.Request, principal *authn.Principal) *http.Request {
		return req.WithContext(authn.ContextWithPrincipal(req.Context(), principal))
	}

	uploadReq := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/v1/storage", strings.NewReader(`{"filename":"invoice.pdf","mime_type":"application/pdf","size":12}`)), alice)
	uploadRec := httptest.NewRecorder()
	h.Upload(uploadRec, uploadReq)
	require.Equal(t, http.StatusOK, uploadRec.Code, uploadRec.Body.String())

	machineReq := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/v1/internal/storage", strings.NewReader(`{"filename":"cert.html","mime_type":"text/html","size":24}`)), agency)
	machineRec := httptest.NewRecorder()
	h.InternalUpload(machineRec, machineReq)
	require.Equal(t, http.StatusOK, machineRec.Code, machineRec.Body.String())

	saved, err := stack.Service.Save(t.Context(), "doc.pdf", "application/pdf", strings.NewReader("pdf-bytes"), int64(len("pdf-bytes")))
	require.NoError(t, err)
	readRef, err := access.Issue(alice, saved.Key, fileaccess.ScopeRead)
	require.NoError(t, err)

	downloadReq := withPrincipal(httptest.NewRequest(http.MethodGet, "/api/v1/storage/"+url.PathEscape(readRef), nil), alice)
	downloadReq.SetPathValue("key", readRef)
	downloadRec := httptest.NewRecorder()
	h.Download(downloadRec, downloadReq)
	require.Equal(t, http.StatusOK, downloadRec.Code, downloadRec.Body.String())

	recs := capture.Records()
	require.Len(t, recs, 3)
	assert.Equal(t, nswaudit.ActionPresignUpload, recs[0].Action)
	assert.Equal(t, nswaudit.ActionPresignUpload, recs[1].Action)
	assert.Equal(t, nswaudit.ActionRead, recs[2].Action)
}

type stubFileRefs map[string]string

func (s stubFileRefs) Issue(_ *authn.Principal, value string, _ ...fileaccess.Scope) (string, error) {
	return value, nil
}

func (s stubFileRefs) Resolve(_ *authn.Principal, ref string, _ fileaccess.Scope) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", fileaccess.ErrInvalid
	}
	return v, nil
}

func sha256Hex(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

func TestTaskFileBinding(t *testing.T) {
	set, err := artifact.LoadSet(context.Background(), testutil.MemLoader{
		"manifest_v1.json": []byte(`{"artifacts":[
			{"id":"task-tpl","kind":"task_template","path":"task_tpl.json"},
			{"id":"step-tpl","kind":"subtask_template","path":"step_tpl.json"},
			{"id":"task-tpl:render","kind":"generic_template","path":"render.json"}
		]}`),
		"task_tpl.json": []byte(`{"id":"task-tpl","type":"APPLICATION","workflow_id":"flow","render_config_id":"task-tpl:render"}`),
		"step_tpl.json": []byte(`{"id":"step-tpl","task_type":"USER_INPUT","output_namespace":"form"}`),
		"render.json":   []byte(`{"id":"task-tpl:render","files":["form.invoice"]}`),
	})
	require.NoError(t, err)

	const (
		oldVal = "jwe.tnsw.old-file"
		newVal = "jwe.tnsw.new-file"
	)
	refs := stubFileRefs{"ref-new": newVal}
	principal := &authn.Principal{Kind: authn.KindUser, IDPUserID: "alice"}
	record := store.TaskRecord{
		TaskTemplateID:       "task-tpl",
		ActiveTaskTemplateID: "step-tpl",
		ManifestVersion:      1,
		Data:                 map[string]any{"form": map[string]any{"invoice": oldVal}},
	}

	t.Run("direct storage records stored keys verbatim", func(t *testing.T) {
		b := taskFileBinding(nswstorage.Config{}, refs, set)
		payload := map[string]any{"invoice": "ref-new"}
		diff, err := b.FromCaller(context.Background(), record, payload, principal)
		require.NoError(t, err)
		assert.Equal(t, newVal, payload["invoice"])
		assert.Equal(t, []string{newVal}, diff.Added)
		assert.Equal(t, []string{oldVal}, diff.Removed)
	})

	t.Run("proxy storage hashes audit diff values", func(t *testing.T) {
		var cfg nswstorage.Config
		cfg.Type = nswstorage.TypeProxy
		b := taskFileBinding(cfg, refs, set)
		payload := map[string]any{"invoice": "ref-new"}
		diff, err := b.FromCaller(context.Background(), record, payload, principal)
		require.NoError(t, err)
		assert.Equal(t, newVal, payload["invoice"])
		assert.Equal(t, []string{sha256Hex(newVal)}, diff.Added)
		assert.Equal(t, []string{sha256Hex(oldVal)}, diff.Removed)
	})
}
