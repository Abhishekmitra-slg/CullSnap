package tree

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v3/process"
)

const script = `const s=require('child_process').spawn;
const a=s(process.execPath,['-e','setInterval(()=>{},1000)'],{stdio:'ignore'});
const b=s(process.execPath,['-e','setInterval(()=>{},1000)'],{stdio:'ignore',detached:true});b.unref();
console.log(a.pid+' '+b.pid);setInterval(()=>{},1000)`

func TestKillsAll(t *testing.T) {
	cmd := exec.Command("node", "-e", script)
	out, _ := cmd.StdoutPipe()
	p, err := Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	begin := time.Now()
	p.Kill()
	t.Log("ended after", time.Since(begin))
	time.Sleep(300 * time.Millisecond)
	for i, f := range strings.Fields(line) {
		pid, _ := strconv.Atoi(f)
		q, err := process.NewProcess(int32(pid))
		if err != nil {
			continue
		}
		st, _ := q.Status()
		if len(st) > 0 && st[0] == process.Zombie {
			continue
		}
		t.Errorf("child %d (%d, detached=%v) still runs", i, pid, i == 1)
		_ = q.Kill()
	}
}
