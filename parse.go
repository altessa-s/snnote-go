// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snnote

/*
#include "snnote/snnote.h"
*/
import "C"

import (
	"math"
	"unsafe"
)

// Parse reads a complete notebook and copies its model before releasing all C memory.
// Optional damaged content is counted in SkippedPages or SkippedStrokes.
// The Go copy has its own ParseBudgetFloor + ParseBudgetMultiple*len(data)
// allocation budget; exceeding it returns ErrLimit and no partial notebook.
func Parse(data []byte) (*Notebook, error) {
	var notebook *C.sn_notebook
	var cerr C.sn_error
	status := C.sn_parse_notebook(bytesPointer(data), C.size_t(len(data)), &notebook, &cerr)
	if err := errorOf(status, &cerr); err != nil {
		return nil, err
	}
	defer C.sn_notebook_free(notebook)
	c := converter{budget: conversionBudget(len(data))}
	if !c.charge(1, unsafe.Sizeof(Notebook{})) {
		return nil, c.err
	}
	out := c.notebook(*notebook)
	if c.err != nil {
		return nil, c.err
	}
	return &out, nil
}

// emptyInput stands in for the bytes of an empty slice, so that an empty input is still a valid
// buffer argument and not a null pointer.
// An empty input is still a valid buffer argument, rather than a null caller error.
var emptyInput [1]byte

// bytesPointer returns a pointer to the first byte of data, or to emptyInput when data is empty.
func bytesPointer(data []byte) *C.uint8_t {
	if len(data) == 0 {
		return (*C.uint8_t)(unsafe.Pointer(&emptyInput[0]))
	}
	return (*C.uint8_t)(unsafe.Pointer(&data[0]))
}

// converter copies a C notebook into Go values. It charges each allocation against a budget, keeps
// the first error, and records fields that were required but null.
type converter struct {
	budget        uint64
	used          uint64
	err           error
	requiredNulls *[]string
}

// conversionBudget saturates rather than wrapping for very large inputs.
func conversionBudget(inputLength int) uint64 {
	if uint64(inputLength) > (math.MaxUint64-ParseBudgetFloor)/ParseBudgetMultiple {
		return math.MaxUint64
	}
	return ParseBudgetFloor + ParseBudgetMultiple*uint64(inputLength)
}

// charge accounts for Go payload storage, not allocator rounding or GC overhead.
// A zero-value converter has the minimum budget, including in test helpers.
func (c *converter) charge(count int, size uintptr) bool {
	if c.err != nil {
		return false
	}
	budget := c.budget
	if budget == 0 {
		budget = ParseBudgetFloor
	}
	if size != 0 && uint64(count) > (budget-c.used)/uint64(size) {
		c.err = &Error{Status: StatusLimit, Message: "Go model copy allocation budget exceeded"}
		return false
	}
	c.used += uint64(count) * uint64(size)
	return true
}

// allocationLength validates a pointer and count pair and charges the budget for count elements of
// the given size. It returns 0 when the conversion has failed or the budget is spent.
func (c *converter) allocationLength(p unsafe.Pointer, count C.size_t, what string, size uintptr) int {
	n := c.arrayLength(p, count, what)
	if !c.charge(n, size) {
		return 0
	}
	return n
}

// length converts a C count to an int. A count too large for an int is kept as the converter's
// error and the result is 0.
func (c *converter) length(n C.size_t, what string) int {
	if c.err != nil {
		return 0
	}

	v, err := goLength(n, what)
	if err != nil {
		c.err = err
	}

	return v
}

// goLength converts a C count or length to a Go int, refusing one past
// math.MaxInt.
func goLength(n C.size_t, what string) (int, error) {
	if uint64(n) > math.MaxInt {
		return 0, errTooLarge(what)
	}

	return int(n), nil
}

// arrayLength validates a C pointer/count pair without inspecting its memory.
// A non-null zero-length allocation is valid; callers must skip the slice.
func (c *converter) arrayLength(p unsafe.Pointer, count C.size_t, what string) int {
	n := c.length(count, what)
	if c.err != nil || n == 0 {
		return 0
	}
	if p == nil {
		c.err = &Error{Status: StatusMalformed, Message: what + " has null storage"}
		return 0
	}
	return n
}

// stringValue copies a C string to a Go string. It keeps embedded NULs and does not use the
// narrower C int of GoStringN.
// Lengths preserve embedded NULs and avoid the narrower C int used by GoStringN.
func (c *converter) stringValue(v C.sn_string) string {
	n := c.allocationLength(unsafe.Pointer(v.data), v.length, "string length", 1)
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(v.data)), n))
}

// string converts a C string to a string pointer, or nil when it is null.
func (c *converter) string(v C.sn_string) *string {
	s := c.stringValue(v)
	if v.data == nil || !c.charge(1, unsafe.Sizeof(s)) {
		return nil
	}
	return &s
}

// requiredString converts a C string that must not be null, and records field when it is.
func (c *converter) requiredString(v C.sn_string, field string) string {
	if v.data == nil && c.requiredNulls != nil {
		*c.requiredNulls = append(*c.requiredNulls, field)
	}
	// The containing struct or slice already accounts for this string header.
	return c.stringValue(v)
}

// bytes copies a C byte buffer to a Go slice, or returns nil when it is empty or the budget is
// spent.
func (c *converter) bytes(v C.sn_bytes) []byte {
	n := c.arrayLength(unsafe.Pointer(v.data), v.size, "byte length")
	if c.err != nil || v.data == nil || !c.charge(n, 1) {
		return nil
	}
	out := make([]byte, n)
	if n > 0 {
		copy(out, unsafe.Slice((*byte)(unsafe.Pointer(v.data)), n))
	}
	return out
}
