//go:build linux && integration

// SPDX-License-Identifier: Apache-2.0
package integration

import (
	"fmt"
	"syscall"
	"unsafe"
)

func ioctlFiemap(fd, req uintptr, buf []byte) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&buf[0])))
	if errno != 0 {
		return fmt.Errorf("FS_IOC_FIEMAP: %w", errno)
	}
	return nil
}
