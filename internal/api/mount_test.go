package api

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestServerPrefixes(t *testing.T) {
	servers := func(raw string) openapi3.Servers { return openapi3.Servers{{URL: raw}} }
	// У операции servers — указатель на срез, в отличие от корня и path item.
	at := func(s openapi3.Servers) *openapi3.Servers { return &s }

	tests := []struct {
		name      string
		root      openapi3.Servers
		item      openapi3.Servers
		operation *openapi3.Servers
		want      string
		wantErr   string
	}{
		{name: "нет servers — корень", want: ""},
		{name: "только корневые servers", root: servers("/root/v1"), want: "/root/v1"},
		{name: "path item перекрывает корень", root: servers("/root/v1"), item: servers("/api/v1"), want: "/api/v1"},
		{name: "операция перекрывает path item", root: servers("/root/v1"), item: servers("/api/v1"), operation: at(servers("/internal")), want: "/internal"},
		{name: "завершающий слеш отбрасывается", item: servers("/api/v1/"), want: "/api/v1"},
		{name: "хост в URL игнорируется", item: servers("https://api.example.com/api/v1"), want: "/api/v1"},
		{name: "переменная в URL не поддерживается", item: servers("/{version}/api"), wantErr: "with variables"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := &openapi3.T{Servers: tt.root, Paths: openapi3.NewPaths()}
			spec.Paths.Set("/x", &openapi3.PathItem{Servers: tt.item, Get: &openapi3.Operation{Servers: tt.operation}})

			prefixes, err := serverPrefixes(spec)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("serverPrefixes: %v", err)
			}
			if got := prefixes["GET /x"]; got != tt.want {
				t.Errorf("prefix = %q, want %q", got, tt.want)
			}
		})
	}
}

// oapi-codegen регистрирует маршруты в синтаксисе Echo, поэтому ключ должен
// быть "GET /lists/:listId", а не "GET /lists/{listId}": иначе путь с
// параметром не найдёт свой префикс и молча смонтируется в корне.
func TestServerPrefixesUseEchoPathSyntax(t *testing.T) {
	spec := &openapi3.T{Paths: openapi3.NewPaths()}
	spec.Paths.Set("/lists/{listId}/items", &openapi3.PathItem{
		Servers: openapi3.Servers{{URL: "/api/v1"}},
		Post:    &openapi3.Operation{},
	})

	prefixes, err := serverPrefixes(spec)
	if err != nil {
		t.Fatalf("serverPrefixes: %v", err)
	}
	if got := prefixes["POST /lists/:listId/items"]; got != "/api/v1" {
		t.Errorf("prefix = %q, want %q", got, "/api/v1")
	}
}
