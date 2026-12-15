package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/labstack/echo/v4"
)

// Mount регистрирует сгенерированные обработчики si на e с учётом servers
// спецификации. oapi-codegen игнорирует servers и регистрирует все пути
// относительно одного BaseURL, поэтому префикс каждой операции берётся здесь
// из встроенной спецификации по правилам OpenAPI: servers операции, затем
// path item, затем корень; операция без servers монтируется в корне.
func Mount(e *echo.Echo, si ServerInterface) error {
	spec, err := GetSpec()
	if err != nil {
		return fmt.Errorf("load embedded spec: %w", err)
	}
	prefixes, err := serverPrefixes(spec)
	if err != nil {
		return err
	}
	RegisterHandlers(&specRouter{router: e, prefixes: prefixes}, si)
	return nil
}

// serverPrefixes возвращает префикс пути для каждой операции спецификации
// с ключом "METHOD /path", где путь записан в синтаксисе Echo (:param вместо
// {param}) — ровно в таком виде oapi-codegen передаёт его при регистрации.
func serverPrefixes(spec *openapi3.T) (map[string]string, error) {
	echoPath := strings.NewReplacer("{", ":", "}", "")
	prefixes := make(map[string]string)
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			servers := spec.Servers
			if len(item.Servers) > 0 {
				servers = item.Servers
			}
			if operation.Servers != nil {
				servers = *operation.Servers
			}
			prefix, err := serverPathPrefix(servers)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			prefixes[method+" "+echoPath.Replace(path)] = prefix
		}
	}
	return prefixes, nil
}

// serverPathPrefix возвращает путь первого server из списка. Для монтирования
// маршрутов значение имеет только путь, хост в URL игнорируется; переменные
// ({var}) не поддерживаются.
func serverPathPrefix(servers openapi3.Servers) (string, error) {
	if len(servers) == 0 {
		return "", nil
	}
	raw := servers[0].URL
	if strings.ContainsAny(raw, "{}") {
		return "", fmt.Errorf("server url %q with variables is not supported", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse server url %q: %w", raw, err)
	}
	return strings.TrimSuffix(u.Path, "/"), nil
}

// specRouter добавляет к регистрируемому пути префикс из servers спецификации.
type specRouter struct {
	router   *echo.Echo
	prefixes map[string]string
}

func (r *specRouter) add(method, path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.router.Add(method, r.prefixes[method+" "+path]+path, h, m...)
}

func (r *specRouter) CONNECT(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodConnect, path, h, m...)
}

func (r *specRouter) DELETE(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodDelete, path, h, m...)
}

func (r *specRouter) GET(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodGet, path, h, m...)
}

func (r *specRouter) HEAD(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodHead, path, h, m...)
}

func (r *specRouter) OPTIONS(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodOptions, path, h, m...)
}

func (r *specRouter) PATCH(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodPatch, path, h, m...)
}

func (r *specRouter) POST(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodPost, path, h, m...)
}

func (r *specRouter) PUT(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodPut, path, h, m...)
}

func (r *specRouter) TRACE(path string, h echo.HandlerFunc, m ...echo.MiddlewareFunc) *echo.Route {
	return r.add(http.MethodTrace, path, h, m...)
}
