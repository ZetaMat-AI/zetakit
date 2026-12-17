package auth

import (
	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/identity"
	"github.com/labstack/echo/v5"
)

// HTTP applies the same policy to a protected ordinary Echo route.
func (g *Guard) HTTP(policy identity.Policy) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			ctx, err := g.authorize(r.Context(), r.Header, policy)
			if err != nil {
				kind, _ := apperr.Classify(err)
				switch kind {
				case apperr.Unauthenticated:
					return echo.ErrUnauthorized.Wrap(err)
				case apperr.PermissionDenied:
					return echo.ErrForbidden.Wrap(err)
				default:
					return echo.ErrServiceUnavailable.Wrap(err)
				}
			}
			c.SetRequest(r.WithContext(ctx))
			return next(c)
		}
	}
}
