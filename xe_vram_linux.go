//go:build linux

package main

import (
	"encoding/binary"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// struct drm_xe_device_query (include/uapi/drm/xe_drm.h).
type xeDeviceQuery struct {
	Extensions uint64
	Query      uint32
	Size       uint32
	Data       uint64
	Reserved   [2]uint64
}

const (
	// DRM_IOWR(DRM_COMMAND_BASE + DRM_XE_DEVICE_QUERY, struct drm_xe_device_query)
	xeIoctlDeviceQuery    = 0xC0286440
	xeQueryMemRegions     = 1
	xeMemRegionSize       = 88 // sizeof(struct drm_xe_mem_region)
	xeMemRegionClassVRAM  = 1
	xeMemRegionsHeaderLen = 8
)

func xeQuery(fd uintptr, q *xeDeviceQuery) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, xeIoctlDeviceQuery, uintptr(unsafe.Pointer(q))); e != 0 {
		return e
	}
	return nil
}

// xeVRAM asks the xe driver for VRAM size and usage. The kernel only fills in
// "used" for callers with CAP_PERFMON (root on Unraid).
func xeVRAM(render string) (total, used uint64, ok bool) {
	f, err := os.OpenFile(render, os.O_RDWR, 0)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	q := xeDeviceQuery{Query: xeQueryMemRegions}
	if xeQuery(f.Fd(), &q) != nil || q.Size < xeMemRegionsHeaderLen {
		return 0, 0, false
	}
	buf := make([]byte, q.Size)
	q.Data = uint64(uintptr(unsafe.Pointer(&buf[0])))
	err = xeQuery(f.Fd(), &q)
	runtime.KeepAlive(buf)
	if err != nil {
		return 0, 0, false
	}
	n := int(binary.LittleEndian.Uint32(buf[0:4]))
	for i := 0; i < n; i++ {
		off := xeMemRegionsHeaderLen + i*xeMemRegionSize
		if off+24 > len(buf) {
			break
		}
		if binary.LittleEndian.Uint16(buf[off:]) == xeMemRegionClassVRAM {
			total += binary.LittleEndian.Uint64(buf[off+8:])
			used += binary.LittleEndian.Uint64(buf[off+16:])
		}
	}
	return total, used, total > 0
}
