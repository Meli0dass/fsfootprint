// SPDX-License-Identifier: Apache-2.0
package filesystem

import (
	"context"
	"fmt"
	"github.com/Meli0dass/fsfootprint/internal/model"
)

type Scanner interface {
	Scan(context.Context, string) ([]model.Extent, error)
}

// UsageProvider reports the filesystem-level used byte count using the same
// allocation view exposed by df (statfs blocks minus free blocks).
type UsageProvider interface {
	UsedBytes(context.Context, string) (uint64, error)
}

type UnsupportedScanner struct{}

func (UnsupportedScanner) Scan(context.Context, string) ([]model.Extent, error) {
	return nil, fmt.Errorf("filesystem scanning is supported only on Linux")
}
