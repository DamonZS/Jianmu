package hindsight

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/DamonZS/Jianmu/internal/proc"
)

func init() {
	if os.Getenv("JIANMU_HINDSIGHT_EMBED") != "1" || len(os.Args) < 3 || !strings.EqualFold(os.Args[1], "/c") {
		return
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	cmd := proc.Command(shell)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = `cmd.exe /d /c ` + strings.Join(os.Args[2:], " ")
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}
