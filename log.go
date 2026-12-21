// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snnote

/*
#include "snnote/log.h"

void sngo_log_install(void);
*/
import "C"

import (
	"strconv"
	"sync"
	"sync/atomic"
)

// LogLevel is how much a diagnostic line matters: a piece of the page was
// lost, or the format held something the parser does not know and read past.
type LogLevel int

// The log levels.
const (
	LogDebug LogLevel = iota
	LogError
)

// String names the level and retains unknown numbers in its fallback.
func (l LogLevel) String() string {
	if l == LogError {
		return "error"
	}
	if l == LogDebug {
		return "debug"
	}
	return "log_level(" + strconv.Itoa(int(l)) + ")"
}

// logHandler is what the C sink calls through. Read on whichever thread is
// parsing and swapped by SetLogger, hence atomic; nil drops every line.
var logHandler atomic.Pointer[func(LogLevel, string)]

// logInstall installs the C sink once per process. The C library retains
// every distinct sink/context pair it is given for the life of the process;
// one install is all that is needed, so the sink stays installed and the Go
// handler decides whether a line is delivered. If the first installation
// fails to allocate, logging stays disabled for the process: the C API
// reports no installation result and sync.Once does not retry.
var logInstall sync.Once

// SetLogger names the function the parser's diagnostics go to, for the whole
// process; nil goes back to silence, which is the default. It may be called
// at any time, from any goroutine.
//
// Each line is handed to the handler on a separate goroutine while the parse
// that produced it waits inside C, and the parse goes on once the handler
// returns. Concurrent parses may call the handler concurrently, so it must
// synchronize shared state. A handler that panics or exits with
// runtime.Goexit loses only that line; the parse continues normally. The
// parse waits for the handler to return, so a handler must not wait for that
// parse. A line goes to the handler that was set when C produced it, so a
// line already in flight may still be delivered after SetLogger, SetLogger(nil)
// included, returns.
//
// Once a logger has been set, the C sink stays installed even while the
// handler is nil: the C library still formats its lines, a few dozen bytes
// each, built only where something was lost or unknown, and the Go side
// drops them.
//
// The handler may call the library, Parse included; the nested parse's lines
// reach the handler too, so a handler that parses must guard against
// recursion itself.
//
// Nothing in a message is a secret: every value is a count, a block type or a
// raw style number, never the page's writing, text or file names.
func SetLogger(handler func(level LogLevel, message string)) {
	if handler == nil {
		logHandler.Store(nil)
		return
	}
	logHandler.Store(&handler)
	logInstall.Do(func() {
		C.sngo_log_install()
	})
}

// sngoLog is the callback the C library calls for each log line. It passes the line to the
// installed logger.
//
//export sngoLog
func sngoLog(level C.int, message *C.char) {
	handler := logHandler.Load()
	if handler == nil {
		return
	}
	line := C.GoString(message)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		(*handler)(LogLevel(level), line)
	}()
	<-done
}
