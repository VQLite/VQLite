//go:build linux

package core

import (
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"strconv"
)

func (s *Segment) createTrainCmd(numThreads int) *exec.Cmd {
	return &exec.Cmd{
		Path: "/proc/self/exe",
		Args: []string{os.Args[0] + "_train", "train", "-segmentWorkDir", s.SegmentConfig.SegmentWorkDir, "-numThreads", strconv.Itoa(numThreads)},
		SysProcAttr: &unix.SysProcAttr{
			Pdeathsig: unix.SIGTERM,
		},
	}
}
