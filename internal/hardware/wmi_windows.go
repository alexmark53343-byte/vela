//go:build windows

package hardware

import (
	"fmt"
	"runtime"
	"time"

	"github.com/yusufpapurcu/wmi"
)

// wmiQuery runs a WMI query with a hard timeout.
//
// WMI is the least reliable dependency in the whole detection path: on a broken
// or busy machine the repository can block for tens of seconds, and a
// background COM call that never returns would hang startup. We therefore run
// it on its own goroutine and give up rather than making the user wait.
func wmiQuery(query string, dst any) error {
	done := make(chan error, 1)
	go func() {
		// WMI is COM, and COM apartments are per-thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("wmi panic: %v", r)
			}
		}()
		done <- wmi.Query(query, dst)
	}()

	select {
	case err := <-done:
		return err
	case <-time.After(8 * time.Second):
		// The goroutine is abandoned deliberately: it holds only its own
		// locked thread and will exit when WMI eventually answers.
		return fmt.Errorf("wmi query timed out")
	}
}
