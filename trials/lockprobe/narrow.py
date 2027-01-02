import re
p = "app/internal/agent/lock/lock.go"
s = open(p).read()
n = re.search(r"const narrow = `(.*?)`", open("probe/trials/lockprobe/probe_test.go.txt").read(), re.S).group(1)
old = 'b.WriteString("(deny file-write*)\\n(deny file-read*)\\n")'
assert old in s
open(p, "w").write(s.replace(old, "b.WriteString(`" + n + "`)"))
