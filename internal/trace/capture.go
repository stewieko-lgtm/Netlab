package trace

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"time"

	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/stewieko-lgtm/netlab/internal/lab"
)

// bpfProgram "icmp or (udp and ip[8] <= 30)" filtresinin Ethernet çerçevesi
// üzerindeki karşılığıdır (yalnızca IPv4; IP başlığı ofset 14'te başlar):
//
//	0: ldh [12]            ; ethertype
//	1: jeq #0x0800 ? 2 : drop
//	2: ldb [23]            ; ip[9] protokol
//	3: jeq #1 ? accept : 4
//	4: jeq #17 ? 5 : drop
//	5: ldb [22]            ; ip[8] TTL
//	6: jgt #30 ? drop : accept
func bpfProgram() []unix.SockFilter {
	const (
		ldH  = unix.BPF_LD | unix.BPF_H | unix.BPF_ABS
		ldB  = unix.BPF_LD | unix.BPF_B | unix.BPF_ABS
		jeq  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		jgt  = unix.BPF_JMP | unix.BPF_JGT | unix.BPF_K
		retK = unix.BPF_RET | unix.BPF_K
	)
	return []unix.SockFilter{
		{Code: ldH, K: 12},
		{Code: jeq, Jt: 0, Jf: 6, K: etherIPv4},
		{Code: ldB, K: ethHdrLen + 9},
		{Code: jeq, Jt: 3, Jf: 0, K: ipProtoICMP},
		{Code: jeq, Jt: 0, Jf: 3, K: ipProtoUDP},
		{Code: ldB, K: ethHdrLen + 8},
		{Code: jgt, Jt: 1, Jf: 0, K: 30},
		{Code: retK, K: 0x40000},
		{Code: retK, K: 0},
	}
}

func htons(v uint16) uint16 { return v<<8 | v>>8 }

// openCapture netnsPath ad alanındaki ifname arayüzüne bağlı, BPF filtreli,
// bloklamayan bir AF_PACKET soketi açar ve *os.File olarak döner (Close
// bekleyen okumayı uyandırır). Soket ad alanına bağlı kalır; thread
// ayrı bir goroutine'de geçici olarak ad alanına geçirilir.
func openCapture(netnsPath, ifname string) (*os.File, error) {
	type res struct {
		f   *os.File
		err error
	}
	ch := make(chan res, 1)
	go func() {
		runtime.LockOSThread()
		f, restored, err := openInNetns(netnsPath, ifname)
		if restored {
			// Thread orijinal ad alanına döndü: güvenle serbest bırak. Dönemediyse
			// kilitli bırakılır; goroutine bitince Go thread'i sonlandırır
			// (kirli thread başka goroutine'lere hiç verilmez).
			runtime.UnlockOSThread()
		}
		ch <- res{f, err}
	}()
	r := <-ch
	return r.f, r.err
}

// openInNetns kilitli thread'de çalışır. restored=false ise thread'in ad alanı
// bilinmiyor/kirli demektir.
func openInNetns(netnsPath, ifname string) (f *os.File, restored bool, err error) {
	if netnsPath == "" || netnsPath == lab.HostNetns {
		f, err = newPacketSocket(ifname)
		return f, true, err
	}
	orig, err := netns.Get()
	if err != nil {
		return nil, true, fmt.Errorf("mevcut netns alınamadı: %w", err)
	}
	defer orig.Close()
	target, err := netns.GetFromPath(netnsPath)
	if err != nil {
		return nil, true, fmt.Errorf("netns %s açılamadı: %w", netnsPath, err)
	}
	defer target.Close()
	if err := netns.Set(target); err != nil {
		return nil, true, fmt.Errorf("netns %s'e geçilemedi: %w", netnsPath, err)
	}
	f, err = newPacketSocket(ifname)
	if rerr := netns.Set(orig); rerr != nil {
		if f != nil {
			f.Close()
		}
		return nil, false, errors.Join(err, fmt.Errorf("orijinal netns'e dönülemedi: %w", rerr))
	}
	return f, true, err
}

// newPacketSocket geçerli thread'in ad alanında soketi açar.
func newPacketSocket(ifname string) (*os.File, error) {
	// Protokol 0: filtre eklenip bind edilene kadar paket almaz.
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("AF_PACKET soketi: %w", err)
	}
	fail := func(what string, err error) (*os.File, error) {
		unix.Close(fd)
		return nil, fmt.Errorf("%s (%s): %w", what, ifname, err)
	}
	prog := bpfProgram()
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}); err != nil {
		return fail("BPF filtresi", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1); err != nil {
		return fail("SO_TIMESTAMPNS", err)
	}
	ifc, err := net.InterfaceByName(ifname)
	if err != nil {
		return fail("arayüz bulunamadı", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_ALL), Ifindex: ifc.Index}); err != nil {
		return fail("bind", err)
	}
	return os.NewFile(uintptr(fd), "netlab-packet-"+ifname), nil
}

// readLoop f kapanana (veya kalıcı hata olana) kadar çerçeveleri okur.
// Soket bilerek kapatıldıysa nil, kalıcı bir okuma hatasında (ENODEV,
// ENETDOWN vb.) o hatayı döner.
func readLoop(f *os.File, handle func(frame []byte, outgoing bool, ts time.Time)) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	buf := make([]byte, 2048)
	oob := make([]byte, 128)
	for {
		var (
			n, oobn int
			from    unix.Sockaddr
			rerr    error
		)
		err := rc.Read(func(fd uintptr) bool {
			n, oobn, _, from, rerr = unix.Recvmsg(int(fd), buf, oob, 0)
			return rerr != unix.EAGAIN
		})
		if err != nil {
			return nil // soket kapandı
		}
		if rerr != nil {
			if rerr == unix.EINTR || rerr == unix.ENOBUFS {
				continue
			}
			return fmt.Errorf("okuma durdu: %w", rerr) // ENETDOWN/ENODEV: arayüz yok oldu
		}
		ll, _ := from.(*unix.SockaddrLinklayer)
		outgoing := ll != nil && ll.Pkttype == unix.PACKET_OUTGOING
		ts := kernelTimestamp(oob[:oobn])
		if ts.IsZero() {
			ts = time.Now()
		}
		handle(buf[:n], outgoing, ts)
	}
}

// kernelTimestamp SCM_TIMESTAMPNS kontrol mesajından zaman damgasını çıkarır.
func kernelTimestamp(oob []byte) time.Time {
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return time.Time{}
	}
	for _, m := range msgs {
		if m.Header.Level != unix.SOL_SOCKET || m.Header.Type != unix.SCM_TIMESTAMPNS {
			continue
		}
		switch len(m.Data) {
		case 16:
			return time.Unix(int64(binary.NativeEndian.Uint64(m.Data[0:8])), int64(binary.NativeEndian.Uint64(m.Data[8:16])))
		case 8:
			return time.Unix(int64(int32(binary.NativeEndian.Uint32(m.Data[0:4]))), int64(int32(binary.NativeEndian.Uint32(m.Data[4:8]))))
		}
	}
	return time.Time{}
}
