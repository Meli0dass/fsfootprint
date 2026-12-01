//go:build !linux

// SPDX-License-Identifier: Apache-2.0
package getfsmap

import (
	"context"
	"fmt"
	"github.com/Meli0dass/fsfootprint/internal/model"
)

type Scanner struct{}

func (Scanner) Scan(context.Context, string) ([]model.Extent, error) {
	return nil, fmt.Errorf("FS_IOC_GETFSMAP is available only on Linux")
}
