package authenticator

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/snapp-incubator/soteria/internal/config"
	"github.com/snapp-incubator/soteria/internal/metric"
	"github.com/snapp-incubator/soteria/internal/topics"
	"github.com/snapp-incubator/soteria/pkg/acl"
	"github.com/snapp-incubator/soteria/pkg/strconv"
	"github.com/snapp-incubator/soteria/pkg/validator"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// AutoAuthenticator is responsible for Acl/Auth/Token of users.
type AutoAuthenticator struct {
	AllowedAccessTypes []acl.AccessType
	TopicManager       *topics.Manager
	Company            string
	JWTConfig          config.JWT
	Validator          validator.Client
	// TenantValidators are the validators of the tenants that have one of their own. The others use Validator.
	TenantValidators map[string]validator.Client
	Parser           *jwt.Parser
	Tenants          Tenants
	Tracer           trace.Tracer
	Metrics          *metric.AutoAuthenticatorMetrics
}

// Auth check user authentication by checking the user's token
// isSuperuser is a flag that authenticator set it true when credentials is related to a superuser.
func (a AutoAuthenticator) Auth(ctx context.Context, tokenString string, tenant string) error {
	ctx, span := a.Tracer.Start(ctx, "auto-authenticator.auth")
	defer span.End()

	headers := http.Header{
		validator.ServiceNameHeader: []string{"soteria"},
		"user-agent":                []string{},
		"X-APP-Version-Code":        []string{""},
		"X-APP-Version":             []string{""},
		"X-APP-Name":                []string{"soteria"},
		"X-Original-URI":            []string{"/v2/auth"},
		"locale":                    []string{"en-US"},
	}

	client := a.Validator

	if a.Tenants.Known(tenant) {
		if own, ok := a.TenantValidators[tenant]; ok {
			client = own
		}

		headers.Set(validator.TenantIDHeader, tenant)
		span.SetAttributes(attribute.String("tenant", tenant))
	}

	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(headers))

	start := time.Now()

	if err := client.Validate(ctx, headers, "bearer "+tokenString); err != nil {
		span.RecordError(err)
		a.Metrics.Latency(time.Since(start).Seconds(), a.Company, err)

		return fmt.Errorf("token is invalid: %w (validator response time %g)", err, time.Since(start).Seconds())
	}

	a.Metrics.Latency(time.Since(start).Seconds(), a.Company, nil)

	return nil
}

// ACL check a user access to a topic.
// nolint: cyclop, dupl
func (a AutoAuthenticator) ACL(
	_ context.Context,
	accessType acl.AccessType,
	tokenString string,
	topic string,
	tenant string,
) (bool, error) {
	if !a.ValidateAccessType(accessType) {
		return false, ErrInvalidAccessType
	}

	var claims jwt.MapClaims

	if _, _, err := a.Parser.ParseUnverified(tokenString, &claims); err != nil {
		return false, ErrInvalidClaims
	}

	if claims[a.JWTConfig.IssName] == nil {
		return false, ErrIssNotFound
	}

	issuer := strconv.ToString(claims[a.JWTConfig.IssName])

	if claims[a.JWTConfig.SubName] == nil {
		return false, ErrSubNotFound
	}

	sub := strconv.ToString(claims[a.JWTConfig.SubName])

	if a.Tenants.Enabled() {
		claims[topics.TenantField] = a.Tenants.Resolve(tenant)
	}

	topicTemplate := a.TopicManager.ParseTopic(topic, issuer, sub, map[string]any(claims))
	if topicTemplate == nil {
		return false, InvalidTopicError{Topic: topic}
	}

	if !topicTemplate.HasAccess(issuer, accessType) {
		return false, TopicNotAllowedError{
			Issuer:     issuer,
			Sub:        sub,
			AccessType: accessType,
			Topic:      topic,
			TopicType:  topicTemplate.Type,
		}
	}

	return true, nil
}

func (a AutoAuthenticator) ValidateAccessType(accessType acl.AccessType) bool {
	return slices.Contains(a.AllowedAccessTypes, accessType)
}

func (a AutoAuthenticator) GetCompany() string {
	return a.Company
}

func (a AutoAuthenticator) Tenant(requested string) string {
	return a.Tenants.Of(requested)
}

func (a AutoAuthenticator) IsSuperuser() bool {
	return false
}
