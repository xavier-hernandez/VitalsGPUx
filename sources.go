package main

import (
	"errors"
	"time"
)

// multiSource merges NVIDIA (nvidia-smi) and Intel (xe) GPUs into one
// snapshot. A failure in one vendor is reported but doesn't hide the other.
type multiSource struct {
	nv    Source
	intel *intelSource
}

func (m *multiSource) Sample() (*Snapshot, error) {
	snap := &Snapshot{Time: time.Now()}
	var errs []error
	if m.nv != nil {
		s, err := m.nv.Sample()
		if err != nil {
			errs = append(errs, err)
		} else {
			snap.Driver, snap.CUDA = s.Driver, s.CUDA
			snap.GPUs = append(snap.GPUs, s.GPUs...)
		}
	}
	if m.intel != nil {
		s, err := m.intel.Sample()
		if err != nil {
			errs = append(errs, err)
		} else {
			snap.XeKernel = s.XeKernel
			snap.GPUs = append(snap.GPUs, s.GPUs...)
		}
	}
	for i := range snap.GPUs {
		snap.GPUs[i].Index = i
	}
	err := errors.Join(errs...)
	if len(snap.GPUs) == 0 && err != nil {
		return nil, err
	}
	return snap, err
}
