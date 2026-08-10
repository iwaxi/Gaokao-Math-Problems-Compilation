package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/cropcore"
)

func TestFrontendContractIsServed(t *testing.T) {
	api, _ := newAPITestHandler(t)
	handler := NewServer(api)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	request.Host = "127.0.0.1:8766"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("frontend status=%d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	for _, id := range []string{"batchDashboard", "batchProgress", "batchActiveList", "batchEvents", "filterConfidenceKind", "previousImage", "nextImage", "trimPass", "filters", "catalog", "cropCanvas", "cropPreview", "saveCrop", "undoCrop", "scanStatus"} {
		if !strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("served frontend missing id=%q", id)
		}
	}
	if _, err := frontendFiles.ReadFile("frontend/app.css"); err != nil {
		t.Fatalf("embedded app.css missing: %v", err)
	}
	if _, err := frontendFiles.ReadFile("frontend/app.js"); err != nil {
		t.Fatalf("embedded app.js missing: %v", err)
	}
}

func TestAPITrimPassRemovesCurrentHashFromLowConfidenceAndCanRevoke(t *testing.T) {
	handler, record := newAPITestHandler(t)
	passBody, _ := json.Marshal(map[string]any{"base_hash": record.Hash, "passed": true})
	passResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/trim-pass", passBody, "")
	if passResponse.Code != http.StatusOK {
		t.Fatalf("pass status=%d body=%s", passResponse.Code, passResponse.Body.String())
	}
	var passed ImageRecord
	if err := json.Unmarshal(passResponse.Body.Bytes(), &passed); err != nil {
		t.Fatal(err)
	}
	if !passed.TrimPassed {
		t.Fatalf("passed record=%+v", passed)
	}

	lowRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/catalog?low_confidence=true", nil)
	lowRequest.Host = "127.0.0.1:8766"
	lowResponse := httptest.NewRecorder()
	handler.ServeHTTP(lowResponse, lowRequest)
	var lowPage CatalogPage
	if err := json.Unmarshal(lowResponse.Body.Bytes(), &lowPage); err != nil {
		t.Fatal(err)
	}
	if lowPage.Total != 0 {
		t.Fatalf("passed trim remains low confidence: %+v", lowPage)
	}

	passedRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/catalog?confidence_kind=trim-passed", nil)
	passedRequest.Host = "127.0.0.1:8766"
	passedResponse := httptest.NewRecorder()
	handler.ServeHTTP(passedResponse, passedRequest)
	var passedPage CatalogPage
	if err := json.Unmarshal(passedResponse.Body.Bytes(), &passedPage); err != nil {
		t.Fatal(err)
	}
	if passedPage.Total != 1 || !passedPage.Items[0].TrimPassed {
		t.Fatalf("passed filter=%+v", passedPage)
	}

	revokeBody, _ := json.Marshal(map[string]any{"base_hash": record.Hash, "passed": false})
	revokeResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/trim-pass", revokeBody, "")
	if revokeResponse.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", revokeResponse.Code, revokeResponse.Body.String())
	}
}

func TestAPIProgressReturnsQueueSnapshot(t *testing.T) {
	root := t.TempDir()
	writeProgressFixture(t, root, "tmp/low_confidence_crop_worklist.tsv", "content/2024/a.tex\tsource/a.pdf\n")
	writeProgressFixture(t, root, "tools/crop/manifest.tsv", "content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tprocessing\tthread-a\n")
	writeProgressFixture(t, root, "tools/crop/events.tsv", "timestamp\tevent\tcontent_path\tagent_id\treason\n2026-08-09T10:01:00+08:00\tactivate\tcontent/2024/a.tex\tthread-a\tlow_confidence_initial\n")
	catalog, err := NewCatalog(root, nil)
	if err == nil {
		t.Fatal("expected catalog creation to fail without img directory")
	}
	_ = catalog

	api := &apiServer{progress: NewProgressReader(root), mux: http.NewServeMux()}
	api.mux.HandleFunc("GET /api/progress", api.handleProgress)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/progress", nil)
	request.Host = "127.0.0.1:8766"
	response := httptest.NewRecorder()
	localOnly(api.mux).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("progress status=%d body=%s", response.Code, response.Body.String())
	}
	var snapshot BatchProgress
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Total != 1 || snapshot.Active != 1 || snapshot.ActiveItems[0].ThreadID != "thread-a" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
}

func TestAPICatalogImageCropConflictAndInvalidBox(t *testing.T) {
	handler, record := newAPITestHandler(t)

	catalogRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/catalog", nil)
	catalogRequest.Host = "127.0.0.1:8766"
	catalogResponse := httptest.NewRecorder()
	handler.ServeHTTP(catalogResponse, catalogRequest)
	if catalogResponse.Code != http.StatusOK {
		t.Fatalf("catalog status=%d body=%s", catalogResponse.Code, catalogResponse.Body.String())
	}
	var page CatalogPage
	if err := json.Unmarshal(catalogResponse.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Items[0].ID != record.ID {
		t.Fatalf("catalog page=%+v", page)
	}

	imageRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/images/"+record.ID, nil)
	imageRequest.Host = "127.0.0.1:8766"
	imageResponse := httptest.NewRecorder()
	handler.ServeHTTP(imageResponse, imageRequest)
	if imageResponse.Code != http.StatusOK || imageResponse.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("image status=%d type=%q", imageResponse.Code, imageResponse.Header().Get("Content-Type"))
	}

	cropBody, _ := json.Marshal(CropCommand{
		Box:      cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5},
		BaseHash: record.Hash,
		WidthCM:  5.5,
	})
	cropResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/crop", cropBody, "")
	if cropResponse.Code != http.StatusOK {
		t.Fatalf("crop status=%d body=%s", cropResponse.Code, cropResponse.Body.String())
	}
	var mutation MutationResult
	if err := json.Unmarshal(cropResponse.Body.Bytes(), &mutation); err != nil {
		t.Fatal(err)
	}
	if mutation.Record.Width != 6 || mutation.Record.Height != 4 {
		t.Fatalf("mutation=%+v", mutation)
	}

	conflictResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/crop", cropBody, "")
	if conflictResponse.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d body=%s", conflictResponse.Code, conflictResponse.Body.String())
	}

	invalidBody, _ := json.Marshal(CropCommand{
		Box:      cropcore.Box{X1: -1, Y1: 0, X2: 4, Y2: 3},
		BaseHash: mutation.Record.Hash,
	})
	invalidResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/crop", invalidBody, "")
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid status=%d body=%s", invalidResponse.Code, invalidResponse.Body.String())
	}
}

func TestAPILocalWriteGuardAndUnknownID(t *testing.T) {
	handler, record := newAPITestHandler(t)
	body, _ := json.Marshal(CropCommand{Box: cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5}, BaseHash: record.Hash})
	foreign := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/crop", body, "https://evil.example")
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status=%d", foreign.Code)
	}
	unknown := performAPIRequest(handler, http.MethodPost, "/api/images/does-not-exist/crop", body, "")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown status=%d", unknown.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "http://evil.example/api/catalog", nil)
	request.Host = "evil.example"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("foreign host status=%d", response.Code)
	}
}

func TestAPIUndoRestoresPreviousImage(t *testing.T) {
	handler, record := newAPITestHandler(t)
	cropBody, _ := json.Marshal(CropCommand{Box: cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5}, BaseHash: record.Hash})
	cropResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/crop", cropBody, "")
	if cropResponse.Code != http.StatusOK {
		t.Fatalf("crop status=%d", cropResponse.Code)
	}
	var cropped MutationResult
	if err := json.Unmarshal(cropResponse.Body.Bytes(), &cropped); err != nil {
		t.Fatal(err)
	}
	undoBody, _ := json.Marshal(map[string]string{"base_hash": cropped.Record.Hash})
	undoResponse := performAPIRequest(handler, http.MethodPost, "/api/images/"+record.ID+"/undo", undoBody, "")
	if undoResponse.Code != http.StatusOK {
		t.Fatalf("undo status=%d body=%s", undoResponse.Code, undoResponse.Body.String())
	}
	var restored MutationResult
	if err := json.Unmarshal(undoResponse.Body.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Record.Hash != record.Hash || restored.Record.Width != 8 || restored.Record.Height != 6 {
		t.Fatalf("restored=%+v", restored.Record)
	}
}

func newAPITestHandler(t *testing.T) (http.Handler, ImageRecord) {
	t.Helper()
	root := t.TempDir()
	relativePath := "img/2024/paper/q1.png"
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(relativePath)), 8, 6)
	report := filepath.Join(root, "report.tsv")
	writeCatalogTestReport(t, report, [][]string{
		{relativePath, "trim-only", "no_repeated_label_height", "8", "6", "", "0", "1bp 2bp 3bp 4bp"},
	})
	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	passes, err := NewTrimPassStore(filepath.Join(root, "trim-passes.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	catalog.AttachTrimPasses(passes)
	if err := catalog.LoadReport(report); err != nil {
		t.Fatal(err)
	}
	record := catalog.Query(CatalogFilter{Page: 1, PageSize: 10}).Items[0]
	layouts, err := NewLayoutStore(filepath.Join(root, "manual.tex"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewImageStore(root, filepath.Join(root, "history"), layouts)
	if err != nil {
		t.Fatal(err)
	}
	return NewAPIServer(catalog, store), record
}

func performAPIRequest(handler http.Handler, method, path string, body []byte, origin string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(body))
	request.Host = "127.0.0.1:8766"
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func readAPIResponseBody(t *testing.T, response *httptest.ResponseRecorder) []byte {
	t.Helper()
	data, err := io.ReadAll(response.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
