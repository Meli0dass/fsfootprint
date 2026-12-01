// SPDX-License-Identifier: Apache-2.0
package version

import "fmt"

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

func String() string {
	return fmt.Sprintf("fsfootprint %s (commit %s, built %s)", Version, Commit, Date)
}
