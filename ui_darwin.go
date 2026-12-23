package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
void runApp(void);
*/
import "C"

import "runtime"

var openPage, finishJob func()

func init() { runtime.LockOSThread() } // Cocoa must run on the main thread

// runUI makes this a normal Mac app: it has a Dock icon, opening it again
// brings the page back, and it can be quit the usual ways.
func runUI(open, finish func()) {
	openPage, finishJob = open, finish
	C.runApp()
}

//export goOpenPage
func goOpenPage() { openPage() }

//export goFinish
func goFinish() { finishJob() }
