// Package schema embeds the canonical ZetaKit protobuf annotations.
package schema

import (
	_ "embed"
	"strings"
)

//go:embed zetakit/v1/options.proto
var options string

// Options returns the schema with a project-local Go package for source-relative generation.
func Options(module string) []byte {
	return []byte(strings.Replace(options, `option go_package = "github.com/ZetaMat-AI/zetakit/`, `option go_package = "`+module+"/", 1))
}
