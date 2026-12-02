// Package proc host süreç ağacını öldürme yardımcılarını içerir (Linux, /proc).
//
// Sınırlamalar (en iyi çaba):
//   - Tree/KillTree anlık /proc görüntüsüne dayanır; tarama sırasında doğan
//     süreçler kaçabilir (kök önce SIGSTOP ile durdurularak azaltılır).
//   - Kökü zaten ölmüş bir exec'in yetimleri (init/subreaper'a devredilmiş) ancak
//     pgid veya sid'leri kökün pid'ine eşitse bulunur.
//   - setsid/setpgid ile kendi oturum/grubuna kaçıp ebeveyni ölmüş süreçler
//     (ör. daemonize olan programlar) kapsanmaz.
//   - pid yeniden kullanımı: çağıran, kök pid'in biçilmediğini (Wait) garanti
//     etmelidir; aksi halde ilgisiz bir süreç hedeflenebilir.
package proc

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
)

type stat struct{ pid, ppid, pgid, sid int }

// readStat /proc/<pid>/stat'tan ppid, pgrp ve session alanlarını okur.
func readStat(pid int) (stat, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return stat{}, false
	}
	// comm parantez içinde ve boşluk içerebilir; son ')' sonrasını ayrıştır.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return stat{}, false
	}
	f := strings.Fields(s[i+1:])
	// f[0]=state f[1]=ppid f[2]=pgrp f[3]=session
	if len(f) < 4 {
		return stat{}, false
	}
	ppid, _ := strconv.Atoi(f[1])
	pgid, _ := strconv.Atoi(f[2])
	sid, _ := strconv.Atoi(f[3])
	return stat{pid, ppid, pgid, sid}, true
}

func all() []stat {
	ents, _ := os.ReadDir("/proc")
	out := make([]stat, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if st, ok := readStat(pid); ok {
			out = append(out, st)
		}
	}
	return out
}

// Tree pid'i, tüm torunlarını ve süreç grubu ya da oturum kimliği pid olan
// süreçleri (yetim kalıp init'e devredilmiş arka plan işleri dahil) döner.
func Tree(pid int) []int {
	ps := all()
	set := map[int]bool{pid: true}
	for _, p := range ps {
		if p.pgid == pid || p.sid == pid {
			set[p.pid] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, p := range ps {
			if !set[p.pid] && set[p.ppid] {
				set[p.pid] = true
				changed = true
			}
		}
	}
	out := make([]int, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	return out
}

// KillTree Tree(pid)'deki tüm süreçlere SIGKILL gönderir. Zaten ölmüş süreçler
// (ESRCH) hata sayılmaz. pid <= 1 reddedilir.
func KillTree(pid int) error {
	if pid <= 1 {
		return errors.New("proc: geçersiz pid")
	}
	var errs []error
	// Önce kökü durdur ki yeni çocuk üretmesin; sonra hepsini öldür.
	_ = syscall.Kill(pid, syscall.SIGSTOP)
	for _, p := range Tree(pid) {
		if p <= 1 {
			continue
		}
		if err := syscall.Kill(p, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// KillSession oturum kimliği sid olan tüm süreçlere SIGKILL gönderir (oturum
// lideri ölmüş olsa da kalan üyeler). sid <= 1 reddedilir. Lider biçildiyse ve
// oturumda hiç üye kalmadıysa sid numarası yeni bir oturuma verilmiş olabilir;
// bu nadir yarış kabul edilmiştir.
func KillSession(sid int) error {
	if sid <= 1 {
		return errors.New("proc: geçersiz sid")
	}
	var errs []error
	for _, p := range all() {
		if p.sid != sid || p.pid <= 1 {
			continue
		}
		if err := syscall.Kill(p.pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
