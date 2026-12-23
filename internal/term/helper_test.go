package term

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func helper(mode string) {
	switch mode {
	case "echo":
		fmt.Println("ready")
		s := bufio.NewScanner(os.Stdin)
		s.Scan()
		fmt.Println("got " + s.Text())
		os.Exit(7)
	case "child-deaf":
		signal.Ignore(syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
		beat()
	case "child":
		beat()
	default: // parent...
		exe, _ := os.Executable()
		child := "child"
		if strings.Contains(mode, "deaf") {
			child = "child-deaf"
		}
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "TERM_TEST="+child)
		if strings.Contains(mode, "newgroup") {
			detach(cmd)
		}
		if err := cmd.Start(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		_ = cmd.Wait()
	}
}

func beat() {
	for range 600 { // a minute at most, whatever the test does
		if f, err := os.OpenFile(os.Getenv("TERM_FILE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString(".")
			_ = f.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
}
