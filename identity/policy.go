package identity

import (
	"context"
	"strings"
)

// Policy is an immutable access rule. Its zero value denies access.
type Policy struct {
	allows func(Principal) bool
}

// Condition accepts either a permission code or a nested policy.
type Condition interface {
	isCondition()
}

func (Code) isCondition()   {}
func (Policy) isCondition() {}

// Only accept values so a typed nil cannot panic during policy construction.
func asPolicy(condition Condition) Policy {
	switch value := condition.(type) {
	case Code:
		return Has(value)
	case Policy:
		return value
	default:
		return Policy{}
	}
}

// Valid reports whether the policy and all its children are configured.
func (p Policy) Valid() bool { return p.allows != nil }

// Public allows requests without a verified identity.
func Public() Policy {
	return Policy{allows: func(Principal) bool { return true }}
}

// Authenticated requires a verified subject, regardless of its grants.
func Authenticated() Policy {
	return Policy{allows: func(p Principal) bool { return p.Subject != "" }}
}

// Audience matches a signed-in subject in exactly one verified application context.
// Missing or blank audiences never match, even if the caller has other grants.
func Audience(name string) Policy {
	if name == "" || strings.TrimSpace(name) != name {
		return Policy{}
	}
	return Policy{allows: func(p Principal) bool {
		return p.Subject != "" && p.Audience == name
	}}
}

// Has requires an exact permission grant.
func Has(code Code) Policy {
	if strings.TrimSpace(string(code)) == "" {
		return Policy{}
	}
	return Policy{allows: func(p Principal) bool {
		return p.Subject != "" && p.grants.Contains(code)
	}}
}

// Any requires at least one matching condition. Empty or invalid groups deny access.
func Any(conditions ...Condition) Policy {
	rules := compile(conditions)
	if len(rules) == 0 {
		return Policy{}
	}
	return Policy{allows: func(p Principal) bool {
		for _, rule := range rules {
			if rule.allows(p) {
				return true
			}
		}
		return false
	}}
}

// All requires every condition to match. Empty or invalid groups deny access.
func All(conditions ...Condition) Policy {
	rules := compile(conditions)
	if len(rules) == 0 {
		return Policy{}
	}
	return Policy{allows: func(p Principal) bool {
		for _, rule := range rules {
			if !rule.allows(p) {
				return false
			}
		}
		return true
	}}
}

// Validate every branch up front, including branches that could short-circuit.
func compile(conditions []Condition) []Policy {
	rules := make([]Policy, len(conditions))
	for i, condition := range conditions {
		rules[i] = asPolicy(condition)
		if !rules[i].Valid() {
			return nil
		}
	}
	return rules
}

// Require checks a verified caller or an anonymous request against the same rule.
func Require(ctx context.Context, condition Condition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, verified := Current(ctx)
	rule := asPolicy(condition)
	if rule.Valid() && rule.allows(p) {
		return nil
	}
	if !verified {
		return ErrUnauthenticated
	}
	return ErrForbidden
}
