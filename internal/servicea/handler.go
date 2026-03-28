package servicea

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"unicode"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const invalidZipcodeMsg = "invalid zipcode"

// RequestRaw decodes the body ensuring cep is present as a JSON string.
type requestRaw struct {
	CEP json.RawMessage `json:"cep"`
}

// ErrorResponse matches the API contract for validation errors.
type ErrorResponse struct {
	Message string `json:"message"`
}

// Handler serves POST / with CEP validation and forwards to Service B.
type Handler struct {
	ServiceBURL string
	Client      *http.Client
}

// NewHandler builds a handler with an OTEL-instrumented HTTP client when client is nil.
func NewHandler(serviceBURL string, client *http.Client) *Handler {
	if client == nil {
		client = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
	}
	return &Handler{ServiceBURL: serviceBURL, Client: client}
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var raw requestRaw
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: invalidZipcodeMsg})
		return
	}

	var cep string
	if len(raw.CEP) == 0 {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: invalidZipcodeMsg})
		return
	}
	if err := json.Unmarshal(raw.CEP, &cep); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: invalidZipcodeMsg})
		return
	}

	if !isValidCEP(cep) {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: invalidZipcodeMsg})
		return
	}

	body, err := json.Marshal(map[string]string{"cep": cep})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	forward, err := http.NewRequestWithContext(r.Context(), http.MethodPost, h.ServiceBURL, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	forward.Header.Set("Content-Type", "application/json")

	resp, err := h.Client.Do(forward)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func isValidCEP(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ServiceBURLFromEnv returns SERVICE_B_URL or a default for local dev.
func ServiceBURLFromEnv() string {
	if v := os.Getenv("SERVICE_B_URL"); v != "" {
		return v
	}
	return "http://localhost:8081/weather"
}
