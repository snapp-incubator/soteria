package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/snapp-incubator/soteria/internal/api"
	"github.com/snapp-incubator/soteria/internal/authenticator"
	"github.com/snapp-incubator/soteria/internal/clientid"
	"github.com/snapp-incubator/soteria/internal/config"
	"github.com/snapp-incubator/soteria/internal/metric"
	"github.com/snapp-incubator/soteria/pkg/validator"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
)

// TestAuthReturnsTheTenant checks the tenant in the answer, which EMQX keeps for /v2/acl, and in the header to the
// validator.
//
//nolint:paralleltest // the cases share the header that the server saw
func TestAuthReturnsTheTenant(t *testing.T) {
	var header string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get(validator.TenantIDHeader)

		w.Header().Set("X-User-Data", "{}")
	}))
	t.Cleanup(server.Close)

	tenants := authenticator.Tenants{Default: "a", Prefixes: map[string]string{"a": "a", "b": "b"}}

	for _, tc := range []struct {
		name, password, header, body string
		tenants                      authenticator.Tenants
	}{
		{"a known tenant", "b", "b", `{"result":"allow","client_attrs":{"tenantID":"b"}}`, tenants},
		{"no tenant", "", "", `{"result":"allow","client_attrs":{"tenantID":"a"}}`, tenants},
		{"an unknown tenant", "c", "", `{"result":"allow","client_attrs":{"tenantID":"a"}}`, tenants},
		{"a vendor without tenants", "b", "", `{"result":"allow"}`, authenticator.Tenants{Default: "", Prefixes: nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := tenantApp(server.URL, tc.tenants)

			body, err := json.Marshal(map[string]string{"username": "token", "token": "token", "password": tc.password})
			require.NoError(t, err)

			header = "unset"
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v2/auth", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req)
			require.NoError(t, err)

			defer func() { _ = resp.Body.Close() }()

			data, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.JSONEq(t, tc.body, string(data))
			require.Equal(t, tc.header, header)
		})
	}
}

func tenantApp(validatorURL string, tenants authenticator.Tenants) *fiber.App {
	tracer := noop.NewTracerProvider().Tracer("")

	a := api.API{
		Authenticators: map[string]authenticator.Authenticator{
			"vendor": authenticator.AutoAuthenticator{
				AllowedAccessTypes: nil,
				TopicManager:       nil,
				Company:            "vendor",
				JWTConfig:          config.JWT{IssName: "iss", SubName: "sub", SigningMethod: "RS512"},
				Validator:          validator.New(validatorURL, time.Second),
				TenantValidators:   nil,
				Parser:             jwt.NewParser(),
				Tenants:            tenants,
				Tracer:             tracer,
				Metrics:            metric.NewAutoAuthenticatorMetrics(),
			},
		},
		DefaultVendor: "vendor",
		Tracer:        tracer,
		Logger:        zap.NewNop(),
		Metrics:       metric.NewAPIMetrics(),
		Parser:        clientid.NewParser(clientid.Config{Patterns: map[string]string{}}),
	}

	app := fiber.New()
	app.Post("/v2/auth", a.Authv2)

	return app
}
