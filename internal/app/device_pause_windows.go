//go:build windows

package app

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

// The default output changing or going away is heard from the audio device
// API itself, COM's, which runs on its own thread in the multithreaded
// apartment. (MyGo's output layer already moves the stream to the new device;
// this watches for the listener who would rather the song pause.)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIMMDeviceEnumerator  = guid{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	ole32                   = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
)

// comCall calls method i of the COM interface obj. Pointers converted to
// uintptr in the call stay valid until it returns (go:uintptrescapes).
//
//go:uintptrescapes
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(ptrOf(obj))
	fn := *(*uintptr)(unsafe.Add(ptrOf(vtbl), i*int(unsafe.Sizeof(uintptr(0)))))
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

// ptrOf converts a native address to a pointer.
func ptrOf(addr uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&addr)) }

// watchDevices watches the default output, pausing the song as it changes.
func (a *app) watchDevices() {
	go func() {
		// The device API needs COM, on this thread from now on.
		runtime.LockOSThread()
		if hr, _, _ := procCoInitializeEx.Call(0, 0); int32(uint32(hr)) < 0 {
			return
		}
		var enum uintptr
		if hr, _, _ := procCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, 0x17,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum))); int32(uint32(hr)) < 0 || enum == 0 {
			return
		}
		defer comCall(enum, 2) // Release
		last := ""
		for range time.Tick(500 * time.Millisecond) {
			id := defaultAudioID(enum)
			// A device coming back where there was none starts nothing: the
			// listener goes on by hand, as the song left off.
			if id != last && last != "" {
				mygo.RunOnMain(a.deviceChanged)
			}
			last = id
		}
	}()
}

// defaultAudioID returns the endpoint ID of the default output, "" for none.
func defaultAudioID(enum uintptr) string {
	var dev uintptr
	// IMMDeviceEnumerator::GetDefaultAudioEndpoint(eRender, eConsole, &dev).
	if hr := comCall(enum, 4, 0, 0, uintptr(unsafe.Pointer(&dev))); int32(uint32(hr)) < 0 || dev == 0 {
		return ""
	}
	defer comCall(dev, 2) // Release
	var p *uint16
	// IMMDevice::GetId(&p).
	if hr := comCall(dev, 5, uintptr(unsafe.Pointer(&p))); int32(uint32(hr)) < 0 || p == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}
