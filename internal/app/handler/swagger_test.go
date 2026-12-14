package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"deposit_month/docs"

	"github.com/gin-gonic/gin"
	"github.com/go-openapi/spec"
)

func swaggerTestRouter() *gin.Engine {
	router := gin.New()
	NewHandler(nil, nil).RegisterHandler(router)
	return router
}

func TestSwaggerContractMatchesAPIRoutes(t *testing.T) {
	data, err := os.ReadFile("../../../docs/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var document spec.Swagger
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document.Swagger != "2.0" || document.BasePath != "/api" {
		t.Fatalf("unexpected Swagger version or base path: %s %s", document.Swagger, document.BasePath)
	}
	want := map[string]bool{
		"GET /api/deposit-months":            true,
		"GET /api/deposit-months/feed":       true,
		"GET /api/deposit-months/draft":      true,
		"POST /api/deposit-months":           true,
		"PUT /api/deposit-months/draft":      true,
		"DELETE /api/deposit-months/{id}":    true,
		"POST /api/deposit-months/{id}/like": true,
		"POST /api/users":                    true,
		"POST /api/users/authentication":     true,
		"POST /api/users/deauthentication":   true,
		"POST /api/users/refresh":            true,
	}
	actual := make(map[string]bool)
	for path, item := range document.Paths.Paths {
		for method, operation := range map[string]*spec.Operation{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put,
			"DELETE": item.Delete, "PATCH": item.Patch, "HEAD": item.Head, "OPTIONS": item.Options,
		} {
			if operation != nil {
				actual[method+" "+document.BasePath+path] = true
			}
		}
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatalf("documented operations differ from the 11 expected operations: %v", actual)
	}
	routes := make(map[string]bool)
	for _, route := range swaggerTestRouter().Routes() {
		if strings.HasPrefix(route.Path, "/api/") {
			routes[route.Method+" "+strings.ReplaceAll(route.Path, ":id", "{id}")] = true
		}
	}
	if !reflect.DeepEqual(actual, routes) {
		t.Fatalf("Swagger operations do not match registered Gin routes: %v", routes)
	}
	feed := document.Paths.Paths["/deposit-months/feed"].Get
	if len(feed.Parameters) != 4 {
		t.Fatalf("expected three query parameters and an optional Authorization header: %v", feed.Parameters)
	}
	for _, parameter := range feed.Parameters {
		if parameter.Name == "Authorization" && parameter.In == "header" && !parameter.Required {
			continue
		}
		if parameter.Required || parameter.In != "query" ||
			(parameter.Name != "id" && parameter.Name != "next" && parameter.Name != "feed_session") {
			t.Fatalf("feed parameters must support requesting the first item without an id: %+v", parameter)
		}
	}
	create := document.Paths.Paths["/deposit-months"].Post
	if !reflect.DeepEqual(create.Consumes, []string{"multipart/form-data"}) || len(create.Parameters) != 3 {
		t.Fatalf("unexpected multipart contract: %+v", create)
	}
	for _, parameter := range create.Parameters {
		if !parameter.Required || parameter.In != "formData" {
			t.Fatalf("multipart fields must be required: %+v", parameter)
		}
		if (parameter.Name == "image" || parameter.Name == "video") && parameter.Type != "file" {
			t.Fatalf("file picker missing for %s", parameter.Name)
		}
	}
	security := document.SecurityDefinitions["BearerAuth"]
	if security == nil || security.Type != "apiKey" || security.In != "header" || security.Name != "Authorization" {
		t.Fatalf("unexpected BearerAuth definition: %+v", security)
	}
	if len(document.Paths.Paths["/users/authentication"].Post.Parameters) != 1 || len(document.Paths.Paths["/users/refresh"].Post.Parameters) != 1 {
		t.Fatal("login and refresh must document their JSON requests")
	}
	if len(document.Paths.Paths["/users/deauthentication"].Post.Security) != 1 {
		t.Fatal("logout must require BearerAuth")
	}
	if _, ok := document.Definitions["dto.UserResponse"].Properties["password"]; ok {
		t.Fatal("password must not appear in the user response")
	}
	if _, ok := document.Definitions["dto.LikeResponse"].Properties["likeCount"]; !ok {
		t.Fatal("like response must preserve the existing likeCount JSON key")
	}

	var generated spec.Swagger
	if err := json.Unmarshal([]byte(docs.SwaggerInfo.ReadDoc()), &generated); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(generated, document) {
		t.Fatal("docs.go and swagger.json are out of sync; regenerate Swagger")
	}
}

func TestSwaggerUIAndTryItOutEndpoints(t *testing.T) {
	router := swaggerTestRouter()
	for _, path := range []string{
		"/swagger/index.html", "/swagger/swagger-ui.css", "/swagger/swagger-ui-bundle.js",
		"/swagger/swagger-initializer.js", "/swagger/doc.json",
	} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusOK || response.Body.Len() == 0 {
				t.Fatalf("Swagger resource %s: status=%d body length=%d", path, response.Code, response.Body.Len())
			}
			if path == "/swagger/index.html" && !strings.Contains(response.Body.String(), "swagger-initializer.js") {
				t.Fatal("Swagger UI bootstrap is missing")
			}
			if path == "/swagger/swagger-initializer.js" && !strings.Contains(response.Body.String(), "SwaggerUIBundle") {
				t.Fatal("Swagger UI initialization is missing")
			}
		})
	}
	for _, tc := range []struct {
		method string
		path   string
		status int
		body   string
	}{
		{http.MethodGet, "/api/deposit-months/feed?id=", 400, "некорректный id"},
		{http.MethodGet, "/api/deposit-months/feed?id=0", 400, "некорректный id"},
		{http.MethodGet, "/api/deposit-months/feed?id=1&next=invalid", 400, "next должен быть true или false"},
		{http.MethodGet, "/api/deposit-months/feed?feed_session=invalid", 400, "некорректный feed_session"},
		{http.MethodGet, "/api/deposit-months?page=0", 400, "page должен быть"},
		{http.MethodGet, "/api/deposit-months?limit=101", 400, "limit должен быть"},
		{http.MethodPost, "/api/users/authentication", 400, "некорректные данные входа"},
		{http.MethodPost, "/api/users/deauthentication", 401, "недействительный токен"},
		{http.MethodGet, "/api/deposit-months/draft", 401, "недействительный токен"},
		{http.MethodPost, "/api/users/refresh", 400, "refresh_token обязателен"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(tc.method, tc.path, nil)
			router.ServeHTTP(response, request)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.body) {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

func TestSwaggerReadyForFrontendGeneration(t *testing.T) {
	var document spec.Swagger
	if err := json.Unmarshal([]byte(docs.SwaggerInfo.ReadDoc()), &document); err != nil {
		t.Fatal(err)
	}
	expected := map[string]*spec.Operation{
		"getDepositMonths":         document.Paths.Paths["/deposit-months"].Get,
		"getDepositMonthFeed":      document.Paths.Paths["/deposit-months/feed"].Get,
		"getDepositMonthDraft":     document.Paths.Paths["/deposit-months/draft"].Get,
		"createDepositMonthDraft":  document.Paths.Paths["/deposit-months"].Post,
		"publishDepositMonthDraft": document.Paths.Paths["/deposit-months/draft"].Put,
		"deleteDepositMonth":       document.Paths.Paths["/deposit-months/{id}"].Delete,
		"setDepositMonthLike":      document.Paths.Paths["/deposit-months/{id}/like"].Post,
		"registerUser":             document.Paths.Paths["/users"].Post,
		"authenticateUser":         document.Paths.Paths["/users/authentication"].Post,
		"deauthenticateUser":       document.Paths.Paths["/users/deauthentication"].Post,
		"refreshUserTokens":        document.Paths.Paths["/users/refresh"].Post,
	}
	for id, operation := range expected {
		if operation == nil || operation.ID != id {
			t.Errorf("expected a stable domain operationId %q, got %+v", id, operation)
		}
	}

	// Response keys are always present, including zero counters and nullable draft fields.
	for _, name := range []string{
		"dto.ErrorResponse", "dto.DeauthenticationResponse", "dto.DepositMonthResponse",
		"dto.DepositMonthWithLikesResponse", "dto.DepositMonthPageResponse", "dto.LikeResponse", "dto.DeleteDepositMonthResponse",
		"dto.UserResponse", "dto.TokenResponse",
	} {
		schema, ok := document.Definitions[name]
		if !ok || len(schema.Properties) == 0 {
			t.Fatalf("response schema %s is missing", name)
		}
		required := make(map[string]bool)
		for _, field := range schema.Required {
			required[field] = true
		}
		for field := range schema.Properties {
			if !required[field] {
				t.Errorf("%s.%s must be present in generated response types", name, field)
			}
		}
	}
	for _, name := range []string{"dto.DepositMonthResponse", "dto.DepositMonthWithLikesResponse"} {
		for _, field := range []string{"description", "image_url", "video_url", "month_number", "days_count", "formed_at"} {
			property := document.Definitions[name].Properties[field]
			if property.Extensions["x-nullable"] != true {
				t.Errorf("%s.%s must allow null for a draft or missing media", name, field)
			}
		}
	}
}
