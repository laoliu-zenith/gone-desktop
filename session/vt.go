package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Linux ioctl numbers (from linux/kd.h and linux/vt.h). They are defined here
// rather than pulled from a third-party package so the desktop stays pure Go.
const (
	kdGetMode   = 0x4B3B
	kdSetMode   = 0x4B3A
	kdGetKBMode = 0x4B44
	kdSetKBMode = 0x4B45

	vtActivate   = 0x5606
	vtWaitActive = 0x5607
	vtRelDisp    = 0x5605

	kdText     = 0x00
	kdGraphics = 0x01

	kOff = 0x04 // keyboard input is ignored by the kernel
)

// VT represents a Linux virtual terminal handed over to the compositor.
// It restores the previous display and keyboard modes on Close.
type VT struct {
	path string
	num  int
	fd   int
	file *os.File // keeps the descriptor alive for the VT's lifetime

	prevVT   int
	prevMode uint8
	prevKB   uint8
	haveMode bool
	haveKB   bool

	once sync.Once
}

// OpenVT opens a virtual terminal. name may be "auto", "ttyN", "N" or an
// absolute path such as /dev/tty2. "auto" uses the currently active VT as
// reported by the kernel; an empty string is treated the same way.
func OpenVT(name string) (*VT, error) {
	path, num, err := resolveVT(name)
	if err != nil {
		return nil, err
	}
	fd, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, fmt.Errorf("session: open %s: %w", path, err)
	}
	v := &VT{path: path, num: num, fd: int(fd.Fd())}
	// Retain the file object so the finalizer cannot close the descriptor
	// while the VT is in use.
	v.file = fd
	var mode, kb uint8
	if ioctlPtr(v.fd, kdGetMode, unsafe.Pointer(&mode)) == nil {
		v.prevMode, v.haveMode = mode, true
	}
	if ioctlPtr(v.fd, kdGetKBMode, unsafe.Pointer(&kb)) == nil {
		v.prevKB, v.haveKB = kb, true
	}
	v.prevVT = activeVT()
	return v, nil
}

// Num returns the VT number (1 for tty1).
func (v *VT) Num() int { return v.num }

// Path returns the device node backing this VT.
func (v *VT) Path() string { return v.path }

// Activate switches to the VT, waits for the switch to complete, sets
// graphics mode and disables kernel keyboard processing. The compositor is
// then the only consumer of key events.
func (v *VT) Activate() error {
	if err := ioctl(v.fd, vtActivate, uintptr(v.num)); err != nil {
		return fmt.Errorf("session: activate %s: %w", v.path, err)
	}
	// VT_WAITACTIVE blocks while the console switch is in progress. Bound
	// the wait so a session started without a real console cannot hang.
	done := make(chan error, 1)
	go func() { done <- ioctl(v.fd, vtWaitActive, uintptr(v.num)) }()
	select {
	case err := <-done:
		if err != nil {
			logf("warn: VT_WAITACTIVE(%d): %v", v.num, err)
		}
	case <-time.After(2 * time.Second):
		return fmt.Errorf("session: timed out waiting for %s", v.path)
	}
	if err := v.SetGraphicsMode(true); err != nil {
		return err
	}
	if err := ioctl(v.fd, kdSetKBMode, kOff); err != nil {
		logf("warn: cannot disable kernel keyboard translation: %v", err)
	}
	return nil
}

// SetGraphicsMode switches between KD_GRAPHICS and KD_TEXT.
func (v *VT) SetGraphicsMode(graphics bool) error {
	mode := uintptr(kdText)
	if graphics {
		mode = kdGraphics
	}
	if err := ioctl(v.fd, kdSetMode, mode); err != nil {
		return fmt.Errorf("session: KDSETMODE(%d): %w", mode, err)
	}
	return nil
}

// Release acknowledges a VT switch request from the kernel (VT_RELDISP).
func (v *VT) Release() error { return ioctl(v.fd, vtRelDisp, 1) }

// Restore puts the terminal back into text mode and reactivates the VT that
// was active before the session started. It is safe to call more than once.
func (v *VT) Restore() {
	v.once.Do(func() {
		if v.haveMode {
			if err := ioctl(v.fd, kdSetMode, uintptr(v.prevMode)); err != nil {
				logf("warn: restore KDSETMODE: %v", err)
			}
		}
		if v.haveKB {
			if err := ioctl(v.fd, kdSetKBMode, uintptr(v.prevKB)); err != nil {
				logf("warn: restore KDSKBMODE: %v", err)
			}
		}
		if v.prevVT > 0 && v.prevVT != v.num {
			if err := ioctl(v.fd, vtActivate, uintptr(v.prevVT)); err != nil {
				logf("warn: reactivate tty%d: %v", v.prevVT, err)
			}
		} else {
			_ = v.Release()
		}
	})
}

// Close restores the terminal and closes the device.
func (v *VT) Close() error {
	v.Restore()
	if v.file != nil {
		return v.file.Close()
	}
	return nil
}

// resolveVT normalises the user-facing VT name into a device path and number.
func resolveVT(name string) (path string, num int, err error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "auto" {
		num = activeVT()
		if num <= 0 {
			return "", 0, errors.New("session: cannot determine active VT (set vt= explicitly)")
		}
		return filepath.Join("/dev", fmt.Sprintf("tty%d", num)), num, nil
	}
	if strings.HasPrefix(name, "/dev/") {
		path = name
	} else if strings.HasPrefix(name, "tty") {
		path = filepath.Join("/dev", name)
		name = strings.TrimPrefix(name, "tty")
	} else {
		path = filepath.Join("/dev", "tty"+name)
	}
	num, err = strconv.Atoi(filepath.Base(path))
	if err != nil || num <= 0 {
		return "", 0, fmt.Errorf("session: invalid VT %q", name)
	}
	return path, num, nil
}

// activeVT reads the kernel's active console from sysfs.
func activeVT() int {
	data, err := os.ReadFile("/sys/class/tty/tty0/active")
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(string(data)), "tty"))
	if err != nil {
		return 0
	}
	return n
}

// ioctl issues an ioctl with an integer argument.
func ioctl(fd int, req, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

// ioctlPtr issues an ioctl whose argument is a pointer to a small value.
func ioctlPtr(fd int, req uintptr, ptr unsafe.Pointer) error {
	return ioctl(fd, req, uintptr(ptr))
}
