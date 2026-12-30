package authenticator_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/snapp-incubator/soteria/internal/authenticator"
	"github.com/snapp-incubator/soteria/internal/config"
	"github.com/snapp-incubator/soteria/internal/topics"
	"github.com/snapp-incubator/soteria/pkg/acl"
	"github.com/snapp-incubator/soteria/pkg/validator"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
)

const (
	tenantA = "tenant-a"
	tenantB = "tenant-b"
)

// tenantVendor has tenant-a with its own name as the prefix, and tenant-b with the prefix b.
func tenantVendor(t *testing.T, kind string) config.Vendor {
	t.Helper()

	key, err := getPublicKey("0")
	require.NoError(t, err)

	vendor := config.SnappVendor()
	vendor.Type = kind
	vendor.Keys = map[string]string{topics.DriverIss: publicPEM(t, key)}
	vendor.Jwt = config.JWT{IssName: "iss", SubName: "sub", SigningMethod: "RS256"}
	vendor.DefaultTenant = tenantA
	vendor.TenantPrefixMap = map[string]string{tenantA: tenantA, tenantB: "b"}
	vendor.Topics = []topics.Topic{{
		Type:     topics.DriverLocation,
		Template: `^{{TenantPrefix .tenant}}/driver/{{.sub}}/location$`,
		Accesses: map[string]acl.AccessType{topics.DriverIss: acl.Pub},
	}}

	return vendor
}

func buildVendor(t *testing.T, vendor config.Vendor, url string) authenticator.Authenticator {
	t.Helper()

	all, err := authenticator.Builder{
		Vendors:         []config.Vendor{vendor},
		Logger:          zap.NewNop(),
		ValidatorConfig: config.Validator{URL: url, Timeout: time.Second, TenantURLs: nil},
		Tracer:          noop.NewTracerProvider().Tracer(""),
	}.Authenticators()
	require.NoError(t, err)

	return all[vendor.Company]
}

func driverToken(t *testing.T) string {
	t.Helper()

	key, err := getPrivateKey("0")
	require.NoError(t, err)

	token, err := getSampleToken(topics.DriverIss, key)
	require.NoError(t, err)

	return token
}

func TestTenants_ACL(t *testing.T) {
	t.Parallel()

	const topicA, topicB = "tenant-a/driver/DXKgaNQa7N5Y7bo/location", "b/driver/DXKgaNQa7N5Y7bo/location"

	cases := []struct {
		name, tenant, allowed, denied string
	}{
		{"no tenant is the default", "", topicA, topicB},
		{"default tenant", tenantA, topicA, topicB},
		{"other tenant", tenantB, topicB, topicA},
		{"unknown tenant is the default", "tenant-c", topicA, "tenant-c/driver/DXKgaNQa7N5Y7bo/location"},
		{"a pattern is not a tenant", ".*", topicA, topicB},
	}

	for _, kind := range []string{"auto", "manual"} {
		auth := buildVendor(t, tenantVendor(t, kind), "")

		for _, c := range cases {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				t.Parallel()

				ok, err := auth.ACL(context.Background(), acl.Pub, driverToken(t), c.allowed, c.tenant)
				require.NoError(t, err)
				require.True(t, ok)

				ok, err = auth.ACL(context.Background(), acl.Pub, driverToken(t), c.denied, c.tenant)
				require.ErrorIs(t, err, authenticator.InvalidTopicError{Topic: c.denied})
				require.False(t, ok)
			})
		}
	}
}

func TestTenants_ValidatorHeader(t *testing.T) {
	t.Parallel()

	withTenants := tenantVendor(t, "auto")

	without := tenantVendor(t, "auto")
	without.DefaultTenant = ""
	without.TenantPrefixMap = nil

	cases := []struct {
		name   string
		vendor config.Vendor
		tenant string
		header []string
	}{
		{"known tenant", withTenants, tenantB, []string{tenantB}},
		{"unknown tenant", withTenants, "tenant-c", nil},
		{"no tenant", withTenants, "", nil},
		{"vendor without tenants", without, tenantB, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got := make(chan []string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				got <- req.Header.Values(validator.TenantIDHeader)

				res.Header().Set("X-User-Data", "{}")
			}))
			t.Cleanup(server.Close)

			require.NoError(t, buildVendor(t, c.vendor, server.URL).Auth(context.Background(), driverToken(t), c.tenant))
			require.Equal(t, c.header, <-got)
		})
	}
}

func TestTenants_Off(t *testing.T) {
	t.Parallel()

	vendor := config.SnappVendor()
	vendor.Type = "auto"

	ok, err := buildVendor(t, vendor, "").
		ACL(context.Background(), acl.Pub, driverToken(t), validDriverLocationTopic, tenantB)
	require.NoError(t, err)
	require.True(t, ok)
}

// The span must cover the call to the validator, which is where the time of a login goes.
func TestAutoAuthenticator_Span(t *testing.T) {
	t.Parallel()

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))

	endedInCall := make(chan int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, _ *http.Request) {
		endedInCall <- len(recorder.Ended())

		res.Header().Set("X-User-Data", "{}")
	}))
	t.Cleanup(server.Close)

	auth, ok := buildVendor(t, tenantVendor(t, "auto"), server.URL).(*authenticator.AutoAuthenticator)
	require.True(t, ok)

	auth.Tracer = provider.Tracer("")

	require.NoError(t, auth.Auth(context.Background(), driverToken(t), tenantB))
	require.Zero(t, <-endedInCall)

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	require.Contains(t, spans[0].Attributes(), attribute.String("tenant", tenantB))
}

// TestTenants_OwnValidator checks that a tenant with a validator of its own is never checked by the common one, and
// that no other client reaches it.
func TestTenants_OwnValidator(t *testing.T) {
	t.Parallel()

	serve := func(name string, got chan<- string) string {
		server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
			got <- name + ":" + req.Header.Get(validator.TenantIDHeader)

			if name == "own" {
				res.WriteHeader(http.StatusUnauthorized)

				return
			}

			res.Header().Set("X-User-Data", "{}")
		}))
		t.Cleanup(server.Close)

		return server.URL
	}

	got := make(chan string, 1)
	vendor := tenantVendor(t, "auto")

	all, err := authenticator.Builder{
		Vendors: []config.Vendor{vendor},
		Logger:  zap.NewNop(),
		ValidatorConfig: config.Validator{
			URL:        serve("common", got),
			Timeout:    time.Second,
			TenantURLs: map[string]string{tenantB: serve("own", got), "tenant-c": "http://unused.invalid"},
		},
		Tracer: noop.NewTracerProvider().Tracer(""),
	}.Authenticators()
	require.NoError(t, err)

	auth := all[vendor.Company]

	require.NoError(t, auth.Auth(context.Background(), driverToken(t), tenantA))
	require.Equal(t, "common:"+tenantA, <-got)

	require.NoError(t, auth.Auth(context.Background(), driverToken(t), ""))
	require.Equal(t, "common:", <-got)

	// tenant-c has a validator, but the vendor does not have that tenant.
	require.NoError(t, auth.Auth(context.Background(), driverToken(t), "tenant-c"))
	require.Equal(t, "common:", <-got)

	// The own validator refuses the token, and the common one, which would accept it, is not asked.
	require.Error(t, auth.Auth(context.Background(), driverToken(t), tenantB))
	require.Equal(t, "own:"+tenantB, <-got)
	require.Empty(t, got)
}
