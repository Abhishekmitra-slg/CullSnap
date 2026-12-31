// Package tree: throwaway trial of ending an agent with everything it started.
package tree

import (
	"os"
	"os/exec"

	"github.com/shirou/gopsutil/v3/process"
)

type Proc struct {
	Cmd  *exec.Cmd
	stop func()
}

// Descendants lists the children of pid and theirs, also those in a session of their own.
func Descendants(pid int32) []*process.Process {
	p, err := process.NewProcess(pid)
	if err != nil {
		return nil
	}
	var all []*process.Process
	kids, _ := p.Children()
	for _, k := range kids {
		all = append(all, k)
		all = append(all, Descendants(k.Pid)...)
	}
	return all
}

func (p *Proc) Kill() {
	kids := Descendants(int32(p.Cmd.Process.Pid))
	born := map[int32]int64{}
	for _, k := range kids {
		born[k.Pid], _ = k.CreateTime()
	}
	p.stop()
	for pid, t := range born {
		if q, err := process.NewProcess(pid); err == nil {
			if now, _ := q.CreateTime(); now == t && int(pid) != os.Getpid() {
				_ = q.Kill()
			}
		}
	}
	_ = p.Cmd.Wait()
}
