package main

import (
	"log"
	"runtime/debug"
	"time"
)

// recoverGo stops a panic in a background goroutine from ending the whole server (and every
// user's terminal and desktop with it). Use it as the first defer of the goroutine, so the
// goroutine's own deferred cleanup still runs before it.
func recoverGo(name string) {
	if r := recover(); r != nil {
		log.Printf("panic in %s (recovered): %v\n%s", name, r, debug.Stack())
	}
}

// goSafeLoop runs a background loop that is meant to run for the life of the process. A panic
// is logged and the loop starts again after a short pause instead of stopping the server.
func goSafeLoop(name string, loop func()) {
	go func() {
		for {
			stopped := func() (normal bool) {
				defer recoverGo(name)
				loop()
				return true
			}()
			if stopped {
				return
			}
			time.Sleep(5 * time.Second)
		}
	}()
}
