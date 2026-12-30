package authenticator

import (
	"context"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
	"github.com/snapp-incubator/soteria/internal/config"
	"github.com/snapp-incubator/soteria/pkg/acl"
)

// AdminAuthenticator is responsible for Acl/Auth/Token of the internal system users,
// these users have admin access.
type AdminAuthenticator struct {
	Key       any
	Company   string
	JwtConfig config.JWT
	Parser    *jwt.Parser
}

// Auth check user authentication by checking the user's token
// isSuperuser is a flag that authenticator set it true when credentials is related to a superuser.
func (a AdminAuthenticator) Auth(_ context.Context, tokenString string, _ string) error {
	_, err := a.Parser.Parse(tokenString, func(
		token *jwt.Token,
	) (any, error) {
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			return nil, ErrInvalidClaims
		}

		if claims[a.JwtConfig.IssName] == nil {
			return nil, ErrIssNotFound
		}

		return a.Key, nil
	})
	if err != nil {
		return fmt.Errorf("token is invalid: %w", err)
	}

	return nil
}

// ACL check a system user access to a topic.
// because we returns is-admin: true, this endpoint shouldn't
// be called.
func (a AdminAuthenticator) ACL(
	_ context.Context,
	_ acl.AccessType,
	_ string,
	_ string,
	_ string,
) (bool, error) {
	return true, nil
}

func (a AdminAuthenticator) ValidateAccessType(_ acl.AccessType) bool {
	return true
}

func (a AdminAuthenticator) GetCompany() string {
	return a.Company
}

// Tenant is empty: an admin has no tenant.
func (a AdminAuthenticator) Tenant(string) string {
	return ""
}

func (a AdminAuthenticator) IsSuperuser() bool {
	return true
}
