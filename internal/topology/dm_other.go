//go:build !linux

// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"fmt"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func deviceIDForPath(path string) (model.DeviceID, error) {
	return "", fmt.Errorf("device stat for %q is supported only on Linux", path)
}
