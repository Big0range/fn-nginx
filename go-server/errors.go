package main

import (
	"encoding/json"
	"net/http"
)

// APIError 对应 Node 端带 err.status 的业务错误，路由层统一转成 { message } JSON
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return e.Message
}

func fail(message string, status int) error {
	if status == 0 {
		status = 500
	}
	return &APIError{Status: status, Message: message}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// writeError 统一以 JSON 返回错误，前端直接展示 message
func writeError(w http.ResponseWriter, err error) {
	status := 500
	message := "服务器内部错误"
	if ae, ok := err.(*APIError); ok {
		if ae.Status != 0 {
			status = ae.Status
		}
		if ae.Message != "" {
			message = ae.Message
		}
	} else if err != nil {
		message = err.Error()
	}
	if status >= 500 {
		logError("接口内部错误:", err)
	}
	writeJSON(w, status, map[string]string{"message": message})
}
