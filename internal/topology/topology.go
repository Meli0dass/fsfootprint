// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"context"
	"fmt"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

type Topology struct {
	Root    model.DeviceID
	Devices map[model.DeviceID]model.BlockDevice
}

func (t *Topology) Device(id model.DeviceID) (model.BlockDevice, bool) {
	if t == nil {
		return model.BlockDevice{}, false
	}
	d, ok := t.Devices[id]
	return d, ok
}

type Discoverer interface {
	Discover(context.Context, model.DeviceID) (*Topology, error)
}

func (t *Topology) Validate() error {
	if t == nil || t.Devices == nil {
		return fmt.Errorf("empty block topology")
	}
	if _, ok := t.Devices[t.Root]; !ok {
		return fmt.Errorf("topology root %s is missing", t.Root)
	}
	return nil
}
