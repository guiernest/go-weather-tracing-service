package serviceb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	msgInvalidZipcode = "invalid zipcode"
	msgNotFound       = "can not find zipcode"
)

// Request is the JSON body from Service A.
type Request struct {
	CEP string `json:"cep"`
}

// ErrorResponse matches the API contract.
type ErrorResponse struct {
	Message string `json:"message"`
}

// SuccessResponse is returned on 200.
type SuccessResponse struct {
	City  string  `json:"city"`
	TempC float64 `json:"temp_C"`
	TempF float64 `json:"temp_F"`
	TempK float64 `json:"temp_K"`
}

// Handler orchestrates ViaCEP and WeatherAPI with manual spans.
type Handler struct {
	HTTPClient *http.Client
	Tracer     trace.Tracer
}

// NewHandler returns a handler with OTEL client transport when httpClient is nil.
func NewHandler(httpClient *http.Client) *Handler {
	if httpClient == nil {
		httpClient = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
	}
	return &Handler{
		HTTPClient: httpClient,
		Tracer:     otel.Tracer("service-b"),
	}
}

// ServeHTTP implements http.Handler for POST /weather.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: msgInvalidZipcode})
		return
	}

	if !isValidCEP(req.CEP) {
		writeJSON(w, http.StatusUnprocessableEntity, ErrorResponse{Message: msgInvalidZipcode})
		return
	}

	ctx := r.Context()
	city, err := h.lookupCity(ctx, req.CEP)
	if err != nil {
		if err == errZipNotFound {
			writeJSON(w, http.StatusNotFound, ErrorResponse{Message: msgNotFound})
			return
		}
		http.Error(w, "location lookup failed", http.StatusBadGateway)
		return
	}

	tempC, err := h.lookupTemperature(ctx, city)
	if err != nil {
		http.Error(w, "weather lookup failed", http.StatusBadGateway)
		return
	}

	resp := SuccessResponse{
		City:  city,
		TempC: round1(tempC),
		TempF: round1(celsiusToFahrenheit(tempC)),
		TempK: round2(celsiusToKelvin(tempC)),
	}
	writeJSON(w, http.StatusOK, resp)
}

var errZipNotFound = fmt.Errorf("zip not found")

func (h *Handler) lookupCity(ctx context.Context, cep string) (string, error) {
	ctx, span := h.Tracer.Start(ctx, "cep_lookup",
		trace.WithSpanKind(trace.SpanKindClient),
	)
	defer span.End()

	u := fmt.Sprintf("https://viacep.com.br/ws/%s/json/", url.PathEscape(cep))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return "", err
	}

	resp, err := h.HTTPClient.Do(httpReq)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("viacep status %d", resp.StatusCode)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return "", err
	}

	var via viaCEPResponse
	if err := json.Unmarshal(body, &via); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return "", err
	}
	if via.Erro {
		span.SetStatus(codes.Error, "not found")
		return "", errZipNotFound
	}
	city := strings.TrimSpace(via.Localidade)
	if city == "" {
		span.SetStatus(codes.Error, "empty city")
		return "", errZipNotFound
	}
	return city, nil
}

func (h *Handler) lookupTemperature(ctx context.Context, city string) (float64, error) {
	ctx, span := h.Tracer.Start(ctx, "temperature_lookup",
		trace.WithSpanKind(trace.SpanKindClient),
	)
	defer span.End()

	key := os.Getenv("WEATHER_API_KEY")
	if key == "" {
		err := fmt.Errorf("WEATHER_API_KEY is not set")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}

	q := url.Values{}
	q.Set("key", key)
	q.Set("q", city)
	q.Set("aqi", "no")
	u := "https://api.weatherapi.com/v1/current.json?" + q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}

	resp, err := h.HTTPClient.Do(httpReq)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("weatherapi status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}

	var w weatherResponse
	if err := json.Unmarshal(body, &w); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}
	return w.Current.TempC, nil
}

type viaCEPResponse struct {
	Localidade string `json:"localidade"`
	Erro       bool   `json:"erro"`
}

type weatherResponse struct {
	Current struct {
		TempC float64 `json:"temp_c"`
	} `json:"current"`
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

func celsiusToFahrenheit(c float64) float64 {
	return c*1.8 + 32
}

func celsiusToKelvin(c float64) float64 {
	return c + 273
}

func round1(v float64) float64 {
	x, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 1, 64), 64)
	return x
}

func round2(v float64) float64 {
	x, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 2, 64), 64)
	return x
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
