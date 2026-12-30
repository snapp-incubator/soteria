package api

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"
)

// AuthRequest is the body payload structure of the auth endpoint.
type AuthRequest struct {
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	ClientID string `json:"client_id,omitempty"`
	TenantID string `json:"tenantID,omitempty"`
}

// Tenant is the tenant that the client asks for. MQTT has no field for it, so a client whose token is in the
// username sends it as the password.
func (r AuthRequest) Tenant() string {
	if r.TenantID != "" {
		return r.TenantID
	}

	return r.Password
}

type AuthResponse struct {
	Result      string `json:"result,omitempty"`
	IsSuperuser bool   `json:"is_superuser,omitempty"`
	ExpireAt    int64  `json:"expire_at,omitempty"`
	// ClientAttrs stay with the client's session in EMQX (5.7 or later).
	ClientAttrs *ClientAttrs `json:"client_attrs,omitempty"`
}

// ClientAttrs name the tenant of a client after its login. The broker sends it back on /v2/acl as
// ${client_attrs.tenantID}.
type ClientAttrs struct {
	TenantID string `json:"tenantID"`
}

func clientAttrs(tenant string) *ClientAttrs {
	if tenant == "" {
		return nil
	}

	return &ClientAttrs{TenantID: tenant}
}

// Authv2 is the handler responsible for authentication.
// Endpoint will be used by EMQ version 5 which supports JSON on both request and response.
// https://www.emqx.io/docs/en/latest/access-control/authn/http.html
// nolint: funlen
func (a API) Authv2(c fiber.Ctx) error {
	ctx, span := a.Tracer.Start(c.Context(), "api.v2.auth")
	defer span.End()

	request := new(AuthRequest)

	if err := c.Bind().Body(request); err != nil {
		span.RecordError(err)

		a.Logger.
			Warn("bad request",
				zap.Error(err),
			)
		a.Metrics.AuthFailed("unknown_company_before_parse_body", "-", err)

		return c.Status(http.StatusOK).JSON(AuthResponse{
			Result:      "deny",
			IsSuperuser: false,
			ExpireAt:    0,
			ClientAttrs: nil,
		})
	}

	vendor, token := ExtractVendorToken(request.Token, request.Username, request.Password)

	auth := a.Authenticator(vendor)

	source := a.Parser.Parse(request.ClientID)

	logger := a.Logger.With(
		zap.String("token", request.Token),
		zap.String("username", request.Username),
		zap.String("password", request.Password),
		zap.String("authenticator", auth.GetCompany()),
		zap.String("client-id", request.ClientID),
		zap.String("source", source),
		zap.String("tenant", request.TenantID),
	)

	span.SetAttributes(
		attribute.String("authenticator", auth.GetCompany()),
		attribute.String("cliend-id", request.ClientID),
		attribute.String("source", source),
		attribute.String("username", request.Username),
		attribute.String("password", request.Password),
	)

	if err := auth.Auth(ctx, token, request.Tenant()); err != nil {
		span.RecordError(err)
		a.Metrics.AuthFailed(auth.GetCompany(), source, err)

		if !errors.Is(err, jwt.ErrTokenExpired) {
			logger.
				Error("auth request is not authorized",
					zap.Error(err),
				)
		}

		return c.Status(http.StatusOK).JSON(AuthResponse{
			Result:      "deny",
			IsSuperuser: false,
			ExpireAt:    0,
			ClientAttrs: nil,
		})
	}

	logger.
		Info("auth ok")
	a.Metrics.AuthSuccess(auth.GetCompany(), source)

	return c.Status(http.StatusOK).JSON(AuthResponse{
		Result:      "allow",
		IsSuperuser: auth.IsSuperuser(),
		ExpireAt:    0,
		ClientAttrs: clientAttrs(auth.Tenant(request.Tenant())),
	})
}
