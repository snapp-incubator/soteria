package authenticator_test

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/snapp-incubator/soteria/internal/authenticator"
	"github.com/snapp-incubator/soteria/internal/config"
	"github.com/snapp-incubator/soteria/internal/topics"
	"github.com/snapp-incubator/soteria/pkg/acl"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
)

func mldsaKey(t *testing.T, params mldsa.Parameters, seed byte) *mldsa.PrivateKey {
	t.Helper()

	key, err := mldsa.NewPrivateKey(params, bytes.Repeat([]byte{seed}, mldsa.PrivateKeySize))
	require.NoError(t, err)

	return key
}

func mldsaToken(t *testing.T, issuer string, key *mldsa.PrivateKey) string {
	t.Helper()

	method := jwt.GetSigningMethod(key.PublicKey().Parameters().String())
	require.NotNil(t, method)

	token, err := jwt.NewWithClaims(method, jwt.MapClaims{
		"iss": issuer,
		"sub": "DXKgaNQa7N5Y7bo",
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(key)
	require.NoError(t, err)

	return token
}

// mldsaAuthenticator builds the snapp vendor, as the service does at its start.
func mldsaAuthenticator(t *testing.T, kind, url string, jwtCfg config.JWT, keys map[string]string,
) (authenticator.Authenticator, error) {
	t.Helper()

	vendor := config.SnappVendor()
	vendor.Type = kind
	vendor.Keys = keys
	vendor.Jwt = jwtCfg

	all, err := authenticator.Builder{
		Vendors:         []config.Vendor{vendor},
		Logger:          zap.NewNop(),
		ValidatorConfig: config.Validator{URL: url, Timeout: time.Second, TenantURLs: nil},
		Tracer:          noop.NewTracerProvider().Tracer(""),
	}.Authenticators()

	return all[vendor.Company], err
}

func mldsaJWT(method string) config.JWT {
	return config.JWT{IssName: "iss", SubName: "sub", SigningMethod: method}
}

func TestMLDSA_ManualAuthenticator(t *testing.T) {
	t.Parallel()

	for _, params := range []mldsa.Parameters{mldsa.MLDSA44(), mldsa.MLDSA65(), mldsa.MLDSA87()} {
		t.Run(params.String(), func(t *testing.T) {
			t.Parallel()

			driver, passenger := mldsaKey(t, params, 1), mldsaKey(t, params, 2)

			auth, err := mldsaAuthenticator(t, "manual", "", mldsaJWT(params.String()), map[string]string{
				topics.DriverIss:    publicPEM(t, driver.PublicKey()),
				topics.PassengerIss: publicPEM(t, passenger.PublicKey()),
			})
			require.NoError(t, err)

			ctx := context.Background()
			token := mldsaToken(t, topics.DriverIss, driver)

			require.NoError(t, auth.Auth(ctx, token, ""))
			require.NoError(t, auth.Auth(ctx, mldsaToken(t, topics.PassengerIss, passenger), ""))

			ok, err := auth.ACL(ctx, acl.Pub, token, validDriverLocationTopic, "")
			require.NoError(t, err)
			require.True(t, ok)

			ok, err = auth.ACL(ctx, acl.Pub, token, invalidDriverLocationTopic, "")
			require.Error(t, err)
			require.False(t, ok)

			// the passenger's key must not sign for a driver.
			forged := mldsaToken(t, topics.DriverIss, passenger)
			require.ErrorIs(t, auth.Auth(ctx, forged, ""), jwt.ErrTokenSignatureInvalid)

			_, err = auth.ACL(ctx, acl.Pub, forged, validDriverLocationTopic, "")
			require.Error(t, err)
		})
	}
}

func TestMLDSA_ManualAuthenticatorRefusesOtherMethods(t *testing.T) {
	t.Parallel()

	key := mldsaKey(t, mldsa.MLDSA65(), 1)

	auth, err := mldsaAuthenticator(t, "manual", "", mldsaJWT("ML-DSA-65"), map[string]string{
		topics.DriverIss: publicPEM(t, key.PublicKey()),
	})
	require.NoError(t, err)

	rsaKey, err := getPrivateKey("0")
	require.NoError(t, err)

	rsaToken, err := getSampleToken(topics.DriverIss, rsaKey)
	require.NoError(t, err)

	require.Error(t, auth.Auth(context.Background(), rsaToken, ""))
	require.Error(t, auth.Auth(context.Background(),
		mldsaToken(t, topics.DriverIss, mldsaKey(t, mldsa.MLDSA44(), 1)), ""))
}

func TestMLDSA_AdminAuthenticator(t *testing.T) {
	t.Parallel()

	key := mldsaKey(t, mldsa.MLDSA65(), 1)

	auth, err := mldsaAuthenticator(t, "admin", "", mldsaJWT("ML-DSA-65"), map[string]string{
		"system": publicPEM(t, key.PublicKey()),
	})
	require.NoError(t, err)

	require.NoError(t, auth.Auth(context.Background(), mldsaToken(t, "admin", key), ""))
	require.Error(t, auth.Auth(context.Background(),
		mldsaToken(t, "admin", mldsaKey(t, mldsa.MLDSA65(), 2)), ""))
}

// The auto authenticator sends the token to the validator and only reads its claims for the ACL.
// Its signing method stays RS512 here, so a user can move to ML-DSA without a new configuration.
func TestMLDSA_AutoAuthenticator(t *testing.T) {
	t.Parallel()

	token := mldsaToken(t, topics.DriverIss, mldsaKey(t, mldsa.MLDSA87(), 1))

	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "bearer "+token {
			res.WriteHeader(http.StatusUnauthorized)

			return
		}

		res.Header().Add("X-User-Data", "{}")
		res.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	auth, err := mldsaAuthenticator(t, "auto", server.URL, mldsaJWT("RS512"), nil)
	require.NoError(t, err)

	require.NoError(t, auth.Auth(context.Background(), token, ""))

	ok, err := auth.ACL(context.Background(), acl.Pub, token, validDriverLocationTopic, "")
	require.NoError(t, err)
	require.True(t, ok)
}

func TestMLDSA_InvalidKeys(t *testing.T) {
	t.Parallel()

	rsaKey, err := getPublicKey("0")
	require.NoError(t, err)

	key44 := publicPEM(t, mldsaKey(t, mldsa.MLDSA44(), 1).PublicKey())

	cases := []struct {
		name   string
		method string
		key    string
		err    error
	}{
		{"not a pem", "ML-DSA-65", "secret", authenticator.ErrMLDSAKeyNotPEM},
		{"rsa key", "ML-DSA-65", publicPEM(t, rsaKey), authenticator.ErrNotMLDSAKey},
		{"key of another ml-dsa", "ML-DSA-65", key44, authenticator.ErrMLDSAKeyMismatch},
		{"unknown ml-dsa", "ML-DSA-99", key44, authenticator.ErrMLDSAKeyMismatch},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			_, err := mldsaAuthenticator(t, "manual", "", mldsaJWT(c.method), map[string]string{topics.DriverIss: c.key})
			require.ErrorIs(t, err, c.err)
		})
	}
}

func TestMLDSA_WrongKeyType(t *testing.T) {
	t.Parallel()

	method := jwt.GetSigningMethod("ML-DSA-44")

	_, err := method.Sign("payload", "not a key")
	require.ErrorIs(t, err, jwt.ErrInvalidKeyType)

	_, err = method.Sign("payload", mldsaKey(t, mldsa.MLDSA65(), 1))
	require.ErrorIs(t, err, jwt.ErrInvalidKeyType)

	require.ErrorIs(t, method.Verify("payload", nil, []byte("hmac key")), jwt.ErrInvalidKeyType)
	require.ErrorIs(t, method.Verify("payload", nil, mldsaKey(t, mldsa.MLDSA65(), 1).PublicKey()), jwt.ErrInvalidKeyType)
}
