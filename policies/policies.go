// Package policies holds the rules that ship inside the fend program.
package policies

import _ "embed"

// Default is the policy used when none is given.
//
//go:embed default.yaml
var Default []byte
