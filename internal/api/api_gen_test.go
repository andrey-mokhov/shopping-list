package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/andrey-mokhov/shopping-list/internal/api"
)

const basePath = "/api/v1"

// stubServer реализует только операции, нужные конкретному тесту:
// вызов любой другой паникует из-за встроенного пустого интерфейса.
type stubServer struct {
	api.StrictServerInterface

	health func(ctx context.Context, request api.GetHealthzRequestObject) (api.GetHealthzResponseObject, error)
	stream func(ctx context.Context, request api.StreamShoppingListEventsRequestObject) (api.StreamShoppingListEventsResponseObject, error)
}

func (s *stubServer) GetHealthz(ctx context.Context, request api.GetHealthzRequestObject) (api.GetHealthzResponseObject, error) {
	return s.health(ctx, request)
}

func (s *stubServer) StreamShoppingListEvents(ctx context.Context, request api.StreamShoppingListEventsRequestObject) (api.StreamShoppingListEventsResponseObject, error) {
	return s.stream(ctx, request)
}

func newRouter(t *testing.T, si api.StrictServerInterface) *echo.Echo {
	t.Helper()

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	if err := api.Mount(e, api.NewStrictHandler(si, nil)); err != nil {
		t.Fatalf("mount handlers: %v", err)
	}
	return e
}

func do(t *testing.T, e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestMountFollowsServers(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatalf("load embedded spec: %v", err)
	}
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatalf("embedded spec is invalid: %v", err)
	}

	registered := map[string]bool{}
	for _, route := range newRouter(t, &stubServer{}).Routes() {
		registered[route.Method+" "+route.Path] = true
	}

	declared := 0
	for path, item := range spec.Paths.Map() {
		echoPath := strings.NewReplacer("{", ":", "}", "").Replace(path)
		prefix := basePath
		if path == "/healthz" {
			prefix = ""
		}
		for method := range item.Operations() {
			declared++
			if !registered[method+" "+prefix+echoPath] {
				t.Errorf("%s %s%s объявлена в спецификации, но маршрут не зарегистрирован", method, prefix, echoPath)
			}
		}
	}

	if len(registered) != declared {
		t.Errorf("зарегистрировано %d маршрутов, в спецификации %d операций", len(registered), declared)
	}
}

func TestHealthz(t *testing.T) {
	e := newRouter(t, &stubServer{
		health: func(ctx context.Context, request api.GetHealthzRequestObject) (api.GetHealthzResponseObject, error) {
			return api.GetHealthz200JSONResponse(api.HealthResponse{Status: "ok"}), nil
		},
	})

	rec := do(t, e, http.MethodGet, "/healthz", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body)
	}
	if contentType := rec.Header().Get(echo.HeaderContentType); !strings.HasPrefix(contentType, echo.MIMEApplicationJSON) {
		t.Errorf("Content-Type = %q, want %s", contentType, echo.MIMEApplicationJSON)
	}
	var got api.HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Status != "ok" {
		t.Errorf("status = %q, want %q", got.Status, "ok")
	}
}

func TestStreamShoppingListEvents(t *testing.T) {
	listID := uuid.Must(uuid.NewV7())
	const frame = "event: item.created\ndata: {\"type\":\"item.created\"}\n\n"

	e := newRouter(t, &stubServer{
		stream: func(ctx context.Context, request api.StreamShoppingListEventsRequestObject) (api.StreamShoppingListEventsResponseObject, error) {
			if request.ListId != listID {
				t.Errorf("ListId = %s, want %s", request.ListId, listID)
			}
			return api.StreamShoppingListEvents200TexteventStreamResponse{Body: io.NopCloser(strings.NewReader(frame))}, nil
		},
	})

	rec := do(t, e, http.MethodGet, basePath+"/lists/"+listID.String()+"/events", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body)
	}
	if contentType := rec.Header().Get(echo.HeaderContentType); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", contentType)
	}
	if !rec.Flushed {
		t.Error("ответ SSE не сброшен через Flush, клиенты получат события с задержкой")
	}
	if rec.Body.String() != frame {
		t.Errorf("body = %q, want %q", rec.Body.String(), frame)
	}
}

func TestInvalidPathParameterReturns400(t *testing.T) {
	rec := do(t, newRouter(t, &stubServer{}), http.MethodGet, basePath+"/lists/not-a-uuid", "")

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d; body: %s", rec.Code, http.StatusBadRequest, rec.Body)
	}
}

func TestUpdateItemRequestDistinguishesAbsentAndNull(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		specified bool
		isNull    bool
		quantity  float64
	}{
		{name: "поле отсутствует — оставить без изменений", body: `{"name": "Молоко"}`},
		{name: "явный null — очистить поле", body: `{"quantity": null}`, specified: true, isNull: true},
		{name: "значение — установить поле", body: `{"quantity": 2}`, specified: true, quantity: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var request api.UpdateItemRequest
			if err := json.Unmarshal([]byte(tt.body), &request); err != nil {
				t.Fatalf("decode %s: %v", tt.body, err)
			}

			if got := request.Quantity.IsSpecified(); got != tt.specified {
				t.Errorf("IsSpecified() = %v, want %v", got, tt.specified)
			}
			if got := request.Quantity.IsNull(); got != tt.isNull {
				t.Errorf("IsNull() = %v, want %v", got, tt.isNull)
			}
			if tt.specified && !tt.isNull {
				got, err := request.Quantity.Get()
				if err != nil || got != tt.quantity {
					t.Errorf("Get() = (%v, %v), want (%v, <nil>)", got, err, tt.quantity)
				}
			}
		})
	}
}
