package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"unicode/utf8"
)

const maxBodyBytes = 256 * 1024

type request struct {
	Version string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	ID      json.RawMessage `json:"id"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *errorData `json:"data,omitempty"`
}

type errorData struct {
	Code string `json:"code"`
}

func (e *rpcError) Error() string { return e.Message }

type method func(json.RawMessage) (any, *rpcError)

func newHandler(address, projectDir, presetDir string) http.Handler {
	operations := methods(projectDir, presetDir)
	_, port, _ := net.SplitHostPort(address)
	localName := net.JoinHostPort("localhost", port)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/rpc":
			http.NotFound(w, r)
			return
		case r.Host != address && r.Host != localName:
			http.Error(w, "use the local RPC address", http.StatusBadRequest)
			return
		case r.Method != http.MethodPost:
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		media, options, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		charset := options["charset"]
		if err != nil || media != "application/json" || (charset != "" && !strings.EqualFold(charset, "utf-8")) {
			http.Error(w, "use application/json with UTF-8", http.StatusUnsupportedMediaType)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "RPC request exceeds 256 KiB", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			http.Error(w, "cannot read RPC request", http.StatusBadRequest)
			return
		}

		reply := dispatch(body, operations)
		if reply == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(reply)
	})
}

func dispatch(body []byte, methods map[string]method) any {
	if !utf8.Valid(body) || !json.Valid(body) {
		return errorResponse(nil, -32700, "Parse error")
	}
	body = bytes.TrimSpace(body)
	if body[0] != '[' {
		reply := call(body, methods)
		if reply == nil {
			return nil
		}
		return reply
	}

	var batch []json.RawMessage
	if err := json.Unmarshal(body, &batch); err != nil || len(batch) == 0 || len(batch) > 32 {
		return errorResponse(nil, -32600, "Batch must contain 1 to 32 requests")
	}
	replies := make([]*response, 0, len(batch))
	for _, item := range batch {
		if reply := call(item, methods); reply != nil {
			replies = append(replies, reply)
		}
	}
	if len(replies) == 0 {
		return nil
	}
	return replies
}

func call(body json.RawMessage, methods map[string]method) *response {
	var req request
	if err := json.Unmarshal(body, &req); err != nil || req.Version != "2.0" || req.Method == "" || !validID(req.ID) {
		return errorResponse(nil, -32600, "Invalid Request")
	}
	run, ok := methods[req.Method]
	if len(req.ID) == 0 {
		if ok {
			_, _ = run(req.Params)
		}
		return nil
	}
	if !ok {
		return errorResponse(req.ID, -32601, "Method not found")
	}
	result, err := run(req.Params)
	return &response{Version: "2.0", ID: req.ID, Result: result, Error: err}
}

func validID(id json.RawMessage) bool {
	if len(id) == 0 || bytes.Equal(id, []byte("null")) {
		return true
	}

	return id[0] == '"' || id[0] == '-' || (id[0] >= '0' && id[0] <= '9')
}

func errorResponse(id json.RawMessage, code int, message string) *response {
	return &response{Version: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}
