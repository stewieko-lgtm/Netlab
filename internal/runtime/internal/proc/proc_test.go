package proc

import (
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool {
	st, ok := readStat(pid)
	if !ok {
		return false
	}
	// Zombi (Z) ölü sayılır.
	b, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(st.pid)).Output()
	return len(b) > 0 && b[0] != 'Z'
}

func TestKillTree(t *testing.T) {
	// Kabuk arka planda torun bırakır; torunun pid'ini stdout'a yazar.
	c := exec.Command("sh", "-c", "sleep 3101 & echo $!; sleep 3102")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	root := c.Process.Pid
	// FAIL durumunda da süreç sızmasın.
	t.Cleanup(func() { _ = KillTree(root); _ = c.Wait() })
	buf := make([]byte, 32)
	n, _ := out.Read(buf)
	child, err := strconv.Atoi(string(buf[:n-1]))
	if err != nil {
		t.Fatalf("pid okunamadı: %q", buf[:n])
	}
	// sh, $!'ı ikinci sleep fork edilmeden yazabilir: ağaç tamamlanana dek yokla.
	var tree []int
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if tree = Tree(root); len(tree) >= 3 || time.Now().After(deadline) {
			break
		}
	}
	if len(tree) < 3 {
		t.Fatalf("ağaç en az 3 süreç içermeli: %v", tree)
	}
	if err := KillTree(c.Process.Pid); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	deadline := time.Now().Add(2 * time.Second)
	for alive(child) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(child) {
		t.Fatalf("torun %d yaşıyor", child)
	}
	if KillTree(1) == nil || KillTree(0) == nil {
		t.Error("pid<=1 reddedilmeli")
	}
}

func TestKillSession(t *testing.T) {
	c := exec.Command("sh", "-c", "sleep 3111 & sleep 3112")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	sid := c.Process.Pid
	t.Cleanup(func() { _ = KillTree(sid); _ = c.Wait() })
	count := func() int {
		n := 0
		for _, p := range all() {
			if p.sid == sid && alive(p.pid) {
				n++
			}
		}
		return n
	}
	for deadline := time.Now().Add(2 * time.Second); count() < 3 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := count(); n < 3 {
		t.Fatalf("oturumda en az 3 süreç beklenirdi: %d", n)
	}
	if err := KillSession(sid); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	for deadline := time.Now().Add(2 * time.Second); count() > 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := count(); n != 0 {
		t.Fatalf("oturumda %d süreç kaldı", n)
	}
	if KillSession(1) == nil || KillSession(0) == nil {
		t.Error("sid<=1 reddedilmeli")
	}
}
