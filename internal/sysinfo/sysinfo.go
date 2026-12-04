// Package sysinfo host kaynak bilgisini (CPU, bellek, yük, disk) /proc'tan okur.
package sysinfo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Snapshot anlık host durumudur.
type Snapshot struct {
	CPUPct   float64 // son iki örnek arası toplam CPU kullanımı, 0..100 (tüm çekirdeklere göre)
	Cores    int
	MemTotal uint64 // bayt
	MemUsed  uint64 // MemTotal-MemAvailable
	MemAvail uint64
	Load     [3]float64
	DiskPath string
	DiskTot  uint64
	DiskFree uint64
}

// Reader /proc ve disk okuyucusudur. İstek başına bekleme yapmaz: CPU yüzdesi
// bir önceki Read çağrısındaki örnekle farktan hesaplanır (ilk çağrıda 0).
type Reader struct {
	proc    string // /proc kökü (testte sahte dizin)
	diskDir string

	mu         sync.Mutex
	prevTotal  uint64
	prevIdle   uint64
	havePrev   bool
	lastCPUPct float64
}

// New Reader döner. procDir boşsa /proc; diskDir statfs yoludur (boşsa "/").
func New(procDir, diskDir string) *Reader {
	if procDir == "" {
		procDir = "/proc"
	}
	if diskDir == "" {
		diskDir = "/"
	}
	return &Reader{proc: procDir, diskDir: diskDir}
}

// Read anlık durumu okur. Okunamayan parçalar sıfır kalır; hepsi başarısızsa hata döner.
func (r *Reader) Read() (Snapshot, error) {
	var s Snapshot
	var errs []error
	if pct, cores, err := r.cpu(); err == nil {
		s.CPUPct, s.Cores = pct, cores
	} else {
		errs = append(errs, err)
	}
	if t, a, err := readMem(filepath.Join(r.proc, "meminfo")); err == nil {
		s.MemTotal, s.MemAvail = t, a
		if t > a {
			s.MemUsed = t - a
		}
	} else {
		errs = append(errs, err)
	}
	if l, err := readLoad(filepath.Join(r.proc, "loadavg")); err == nil {
		s.Load = l
	} else {
		errs = append(errs, err)
	}
	s.DiskPath = r.diskDir
	var st syscall.Statfs_t
	if err := syscall.Statfs(r.diskDir, &st); err == nil {
		s.DiskTot = st.Blocks * uint64(st.Bsize)
		s.DiskFree = st.Bavail * uint64(st.Bsize)
	} else {
		errs = append(errs, err)
	}
	if len(errs) == 4 {
		return s, errors.Join(errs...)
	}
	return s, nil
}

// cpu /proc/stat toplam satırından yüzdeyi, çekirdek sayısını cpuN satırlarından çıkarır.
func (r *Reader) cpu() (float64, int, error) {
	b, err := os.ReadFile(filepath.Join(r.proc, "stat"))
	if err != nil {
		return 0, 0, err
	}
	var total, idle uint64
	cores, ok := 0, false
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) == 0 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			cores++
			continue
		}
		// user nice system idle iowait irq softirq steal (guest zaten user içinde)
		if len(f) < 5 {
			return 0, 0, fmt.Errorf("sysinfo: /proc/stat biçimi geçersiz")
		}
		for i := 1; i < len(f) && i <= 8; i++ {
			v, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return 0, 0, err
			}
			total += v
			if i == 4 || i == 5 { // idle + iowait
				idle += v
			}
		}
		ok = true
	}
	if !ok {
		return 0, 0, fmt.Errorf("sysinfo: /proc/stat'ta cpu satırı yok")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.havePrev && total > r.prevTotal {
		dt, di := total-r.prevTotal, idle-r.prevIdle
		if di > dt {
			di = dt
		}
		r.lastCPUPct = float64(dt-di) / float64(dt) * 100
	}
	// Aynı örnek tekrar okunursa (dt==0) önceki yüzde korunur.
	if !r.havePrev || total > r.prevTotal {
		r.prevTotal, r.prevIdle, r.havePrev = total, idle, true
	}
	return r.lastCPUPct, cores, nil
}

func readMem(path string) (total, avail uint64, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	var gotT, gotA bool
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		var dst *uint64
		switch f[0] {
		case "MemTotal:":
			dst, gotT = &total, true
		case "MemAvailable:":
			dst, gotA = &avail, true
		default:
			continue
		}
		v, perr := strconv.ParseUint(f[1], 10, 64)
		if perr != nil {
			return 0, 0, perr
		}
		if len(f) > 2 && strings.EqualFold(f[2], "kB") {
			v *= 1024
		}
		*dst = v
	}
	if !gotT || !gotA {
		return 0, 0, fmt.Errorf("sysinfo: meminfo'da MemTotal/MemAvailable yok")
	}
	return total, avail, nil
}

func readLoad(path string) ([3]float64, error) {
	var l [3]float64
	b, err := os.ReadFile(path)
	if err != nil {
		return l, err
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return l, fmt.Errorf("sysinfo: loadavg biçimi geçersiz")
	}
	for i := 0; i < 3; i++ {
		if l[i], err = strconv.ParseFloat(f[i], 64); err != nil {
			return l, err
		}
	}
	return l, nil
}
