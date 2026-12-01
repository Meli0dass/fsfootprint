//go:build !linux

// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"context"
	"fmt"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

type SysfsDiscoverer struct{}

func (SysfsDiscoverer) Discover(context.Context, model.DeviceID) (*Topology, error) {
	return nil, fmt.Errorf("sysfs block topology is supported only on Linux")
}
