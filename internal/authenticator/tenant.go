package authenticator

// Tenants are the tenants that share one vendor. The zero value turns tenant support off.
type Tenants struct {
	// Default is the tenant of a client that names no tenant, or one that the vendor does not have.
	Default string
	// Prefixes maps each tenant of the vendor to the prefix of its topics.
	Prefixes map[string]string
}

// Enabled reports whether the vendor has tenants.
func (t Tenants) Enabled() bool {
	return t.Default != "" || len(t.Prefixes) > 0
}

// Known reports whether the vendor has the given tenant.
func (t Tenants) Known(tenant string) bool {
	_, ok := t.Prefixes[tenant]

	return ok
}

// Resolve returns the requested tenant when the vendor has it, and the default tenant otherwise.
// The result never holds text of the client that is not in the configuration, so it is safe in a topic template.
func (t Tenants) Resolve(requested string) string {
	if t.Known(requested) {
		return requested
	}

	return t.Default
}

// Of is Resolve for a vendor that may have no tenants: then it returns an empty string.
func (t Tenants) Of(requested string) string {
	if !t.Enabled() {
		return ""
	}

	return t.Resolve(requested)
}
