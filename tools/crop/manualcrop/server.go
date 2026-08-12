package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed frontend/index.html frontend/app.css frontend/app.js
var frontendFiles embed.FS

type apiServer struct {
	catalog  *Catalog
	store    *ImageStore
	progress *ProgressReader
	mux      *http.ServeMux
}

func NewAPIServer(catalog *Catalog, store *ImageStore) http.Handler {
	server := &apiServer{catalog: catalog, store: store, progress: NewProgressReader(catalog.Root()), mux: http.NewServeMux()}
	server.mux.HandleFunc("GET /api/catalog", server.handleCatalog)
	server.mux.HandleFunc("POST /api/rescan", server.handleRescan)
	server.mux.HandleFunc("GET /api/progress", server.handleProgress)
	server.mux.HandleFunc("GET /api/progress/stream", server.handleProgressStream)
	server.mux.HandleFunc("GET /api/images/{id}", server.handleImage)
	server.mux.HandleFunc("GET /api/images/{id}/thumbnail", server.handleImage)
	server.mux.HandleFunc("GET /api/images/{id}/history", server.handleHistory)
	server.mux.HandleFunc("POST /api/images/{id}/crop", server.handleCrop)
	server.mux.HandleFunc("POST /api/images/{id}/undo", server.handleUndo)
	server.mux.HandleFunc("POST /api/images/{id}/trim-pass", server.handleTrimPass)
	return localOnly(server.mux)
}

func (server *apiServer) handleProgress(response http.ResponseWriter, _ *http.Request) {
	snapshot, err := server.progress.Snapshot()
	if err != nil {
		writeAPIError(response, http.StatusInternalServerError, "progress_failed", err.Error())
		return
	}
	writeJSON(response, http.StatusOK, snapshot)
}

func (server *apiServer) handleProgressStream(response http.ResponseWriter, request *http.Request) {
	flusher, ok := response.(http.Flusher)
	if !ok {
		writeAPIError(response, http.StatusInternalServerError, "stream_unsupported", "服务器不支持实时流")
		return
	}
	response.Header().Set("Content-Type", "text/event-stream")
	response.Header().Set("Cache-Control", "no-cache, no-transform")
	response.Header().Set("Connection", "keep-alive")
	response.WriteHeader(http.StatusOK)
	writeSnapshot := func() bool {
		snapshot, err := server.progress.Snapshot()
		if err != nil {
			snapshot = BatchProgress{UpdatedAt: time.Now(), Error: err.Error()}
		}
		data, marshalErr := json.Marshal(snapshot)
		if marshalErr != nil {
			return false
		}
		if _, writeErr := fmt.Fprintf(response, "event: progress\ndata: %s\n\n", data); writeErr != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeSnapshot() {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-request.Context().Done():
			return
		case <-ticker.C:
			if !writeSnapshot() {
				return
			}
		}
	}
}

func NewServer(api http.Handler) http.Handler {
	frontend, err := fs.Sub(frontendFiles, "frontend")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/", http.FileServer(http.FS(frontend)))
	return localOnly(securityHeaders(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; style-src 'self'; script-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		response.Header().Set("X-Content-Type-Options", "nosniff")
		response.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(response, request)
	})
}

func (server *apiServer) handleCatalog(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter := CatalogFilter{
		Status:         query.Get("status"),
		Reason:         query.Get("reason"),
		Year:           query.Get("year"),
		Paper:          query.Get("paper"),
		Query:          query.Get("q"),
		LowConfidence:  parseBool(query.Get("low_confidence")),
		ConfidenceKind: query.Get("confidence_kind"),
		Page:           parseInt(query.Get("page")),
		PageSize:       parseInt(query.Get("page_size")),
	}
	if rawManual := query.Get("manual"); rawManual != "" {
		value := parseBool(rawManual)
		filter.Manual = &value
	}
	writeJSON(response, http.StatusOK, server.catalog.Query(filter))
}

func (server *apiServer) handleTrimPass(response http.ResponseWriter, request *http.Request) {
	record, ok := server.catalog.Resolve(request.PathValue("id"))
	if !ok {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	var command struct {
		BaseHash string `json:"base_hash"`
		Passed   bool   `json:"passed"`
	}
	if err := decodeJSON(response, request, &command); err != nil {
		writeAPIError(response, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if command.BaseHash == "" || command.BaseHash != record.Hash {
		writeAPIError(response, http.StatusConflict, "conflict", "图片已变化，请刷新后重试")
		return
	}
	updated, err := server.catalog.SetTrimPass(record, command.Passed)
	if err != nil {
		writeAPIError(response, http.StatusBadRequest, "invalid_trim_pass", err.Error())
		return
	}
	writeJSON(response, http.StatusOK, updated)
}

func (server *apiServer) handleRescan(response http.ResponseWriter, request *http.Request) {
	if server.catalog.StartRefresh(context.Background()) {
		writeJSON(response, http.StatusAccepted, map[string]any{"scanning": true})
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"scanning": true})
}

func (server *apiServer) handleImage(response http.ResponseWriter, request *http.Request) {
	record, ok := server.catalog.Resolve(request.PathValue("id"))
	if !ok {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	path, err := server.store.safePath(record.Path)
	if err != nil {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	etag := `"` + record.Hash + `"`
	if request.Header.Get("If-None-Match") == etag {
		response.WriteHeader(http.StatusNotModified)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeAPIError(response, http.StatusInternalServerError, "read_failed", "读取图片失败")
		return
	}
	contentType := "image/png"
	if record.Format == "jpeg" {
		contentType = "image/jpeg"
	}
	response.Header().Set("Content-Type", contentType)
	response.Header().Set("Cache-Control", "private, no-cache")
	response.Header().Set("ETag", etag)
	response.Header().Set("Content-Length", strconv.Itoa(len(data)))
	response.WriteHeader(http.StatusOK)
	_, _ = response.Write(data)
}

func (server *apiServer) handleCrop(response http.ResponseWriter, request *http.Request) {
	record, ok := server.catalog.Resolve(request.PathValue("id"))
	if !ok {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	var command CropCommand
	if err := decodeJSON(response, request, &command); err != nil {
		writeAPIError(response, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	result, err := server.store.Crop(request.Context(), record, command)
	if err != nil {
		writeMutationError(response, err)
		return
	}
	server.catalog.Update(result.Record)
	writeJSON(response, http.StatusOK, result)
}

func (server *apiServer) handleUndo(response http.ResponseWriter, request *http.Request) {
	record, ok := server.catalog.Resolve(request.PathValue("id"))
	if !ok {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	var command struct {
		BaseHash string `json:"base_hash"`
	}
	if err := decodeJSON(response, request, &command); err != nil {
		writeAPIError(response, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	result, err := server.store.Undo(request.Context(), record, command.BaseHash)
	if err != nil {
		writeMutationError(response, err)
		return
	}
	server.catalog.Update(result.Record)
	writeJSON(response, http.StatusOK, result)
}

func (server *apiServer) handleHistory(response http.ResponseWriter, request *http.Request) {
	record, ok := server.catalog.Resolve(request.PathValue("id"))
	if !ok {
		writeAPIError(response, http.StatusNotFound, "not_found", "图片不存在")
		return
	}
	count := server.store.historyCount(record.ID)
	writeJSON(response, http.StatusOK, map[string]any{"count": count, "can_undo": count > 0})
}

func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if !isLocalHost(request.Host) {
			writeAPIError(response, http.StatusForbidden, "local_only", "仅允许本机访问")
			return
		}
		if request.Method != http.MethodGet && request.Method != http.MethodHead && request.Method != http.MethodOptions {
			if origin := request.Header.Get("Origin"); origin != "" && !isLocalOrigin(origin) {
				writeAPIError(response, http.StatusForbidden, "origin_rejected", "拒绝跨站写入请求")
				return
			}
		}
		next.ServeHTTP(response, request)
	})
}

func isLocalHost(hostport string) bool {
	host := hostport
	if parsed, _, err := net.SplitHostPort(hostport); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func isLocalOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && isLocalHost(parsed.Host)
}

func decodeJSON(response http.ResponseWriter, request *http.Request, destination any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("请求数据无效: %w", err)
	}
	return nil
}

func writeMutationError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrConflict):
		writeAPIError(response, http.StatusConflict, "conflict", "图片已变化，请刷新后重试")
	case errors.Is(err, ErrInvalidBox):
		writeAPIError(response, http.StatusBadRequest, "invalid_box", "裁切框无效或超出图片范围")
	case errors.Is(err, ErrNoChange):
		writeAPIError(response, http.StatusBadRequest, "no_change", "裁切框覆盖整张图片")
	case errors.Is(err, ErrNoHistory):
		writeAPIError(response, http.StatusConflict, "no_history", "没有可撤销版本")
	case errors.Is(err, ErrUnsafePath):
		writeAPIError(response, http.StatusForbidden, "unsafe_path", "图片路径不安全")
	default:
		writeAPIError(response, http.StatusInternalServerError, "write_failed", "保存失败："+err.Error())
	}
}

func writeAPIError(response http.ResponseWriter, status int, code, message string) {
	writeJSON(response, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.Header().Set("Cache-Control", "no-store")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(value)
}

func parseBool(value string) bool {
	parsed, _ := strconv.ParseBool(value)
	return parsed
}

func parseInt(value string) int {
	parsed, _ := strconv.Atoi(value)
	return parsed
}
