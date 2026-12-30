package authenticator

import (
	"context"

	"github.com/snapp-incubator/soteria/pkg/acl"
)

type Authenticator interface {
	// Auth check user authentication by checking the user's token.
	// it returns error in case of any issue with the user token.
	// tenant is what the client asks for, and it can be empty or unknown.
	Auth(
		ctx context.Context,
		tokenString string,
		tenant string,
	) error

	// ACL check a user access to a topic.
	// tenant is what the broker reports for the client, and it can be empty or unknown.
	ACL(
		ctx context.Context,
		accessType acl.AccessType,
		tokenString string,
		topic string,
		tenant string,
	) (bool, error)

	// ValidateAccessType checks access type for specific topic
	ValidateAccessType(accessType acl.AccessType) bool

	// GetCompany Return the Company Field of The Inherited Objects
	GetCompany() string

	// Tenant returns the tenant of a client that asks for the given one, or an empty string when the vendor has no
	// tenants.
	Tenant(requested string) string

	// IsSuperuser changes the Auth response in case of successful authentication
	// and shows user as superuser which disables the ACL.
	IsSuperuser() bool
}
