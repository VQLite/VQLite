//go:build darwin

package core

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"github.com/rs/zerolog/log"
)

func (s *Segment) createTrainCmd(numThreads int) *exec.Cmd {
	currentExecutable, err := os.Executable()
	if err != nil {
		log.Error().Err(err).Msg("get current executable failed")
		return nil
	}

	return &exec.Cmd{
		Path: currentExecutable,
		Args: []string{os.Args[0] + "_train", "train", "-segmentWorkDir", s.SegmentConfig.SegmentWorkDir, "-numThreads", strconv.Itoa(numThreads)},
		SysProcAttr: &syscall.SysProcAttr{
			Setpgid: true, // 创建新的进程组
		},
	}
}
